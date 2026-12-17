#include "pch.h"
#include "Bridge.h"
#include "Scanner.h"
#include "WaitJob.h"

namespace
{
std::string CurrentReplayId(const Bridge& b)
{
    if (!b.gw->IsInReplay())
        return "";
    auto rs = b.gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return "";
    auto r = rs.GetReplay();
    return r.IsNull() ? "" : r.GetId().ToString();
}

float CurrentSpeed(ReplayServerWrapper& rs)
{
    auto wi = rs.GetWorldInfo();
    return wi.IsNull() ? 1.0f : wi.GetDemoPlayTimeDilation();
}
} // namespace

json ReplayInfo(const Bridge& b)
{
    auto rs = b.Replay();
    auto r = rs.GetReplay();
    json info{
        {"frame", rs.GetCurrentReplayFrame()},
        {"time", rs.GetReplayTimeElapsed()},
        {"seconds_remaining", rs.GetSecondsRemaining()},
        {"overtime", rs.GetbOverTime() != 0},
        {"speed", CurrentSpeed(rs)},
    };
    if (!r.IsNull())
    {
        info["id"] = r.GetId().ToString();
        info["name"] = r.GetReplayName().ToString();
        info["map"] = r.GetMapName(); // arena the replay was recorded on
        info["shown_map"] = b.gw->GetCurrentMap();
        info["num_frames"] = r.GetNumFrames();
        info["fps"] = r.GetRecordFPS();
        info["file"] = r.GetFilePath().ToString();
    }
    if (!r.IsNull())
    {
        // Every clock the SDK offers, to pin down which one SkipToTime uses.
        info["times"] = {
            {"server_elapsed", rs.GetReplayTimeElapsed()},
            {"current_time", r.GetCurrentTime()},
            {"playback_time", r.GetPlaybackTime()},
            {"replay_time_seconds", r.GetReplayTimeSeconds()},
            {"frame_over_fps", r.GetRecordFPS() > 0 ? rs.GetCurrentReplayFrame() / r.GetRecordFPS() : 0.0f},
        };
    }
    json score = json::array();
    for (auto team : rs.GetTeams())
        score.push_back(team.IsNull() ? 0 : team.GetScore());
    info["score"] = score;
    try
    {
        auto viewer = b.Viewer();
        info["paused"] = viewer.GetbPausedForScrub() != 0;
        info["camera_mode"] = viewer.GetCameraMode();
        info["focus"] = viewer.GetFocusActorString();
    }
    catch (const RpcError&)
    {
        // HUD not ready yet; playhead info above is still valid.
    }
    return info;
}

void RegisterReplayHandlers(Bridge& b)
{
    b.rpc.Register("replay.info", "Open replay: id, map, frames, fps, playhead, clock, speed, score, camera mode",
                   [&b](const json&, const Responder& r) { r.Ok(ReplayInfo(b)); });

    b.rpc.Register(
        "replay.open",
        "Open a .replay file {path, time?, expected_id?, timeout?}; replies once it is playing",
        [&b](const json& p, const Responder& r) {
            const auto path = Param<std::string>(p, "path");
            const auto time = ParamOr<float>(p, "time", 0.0f);
            const auto expected = ParamOr<std::string>(p, "expected_id", "");
            const auto timeout = ParamOr<float>(p, "timeout", 60.0f);
            if (!std::filesystem::exists(Utf8ToWide(path)))
                throw RpcError(rpc::kInvalidParams, "file not found: " + path);
            if (b.rpc.HasExclusiveJob())
                throw RpcError(rpc::kBusy, "a scan is running");

            const auto previous = CurrentReplayId(b);
            b.camera_hold = {};
            b.Trail(std::format("reload #{} begin: replay.open at {:.2f}s", ++b.reload_count, time));
            b.gw->PlayReplayFromTime(Utf8ToWide(path), time);

            // Wait until the new replay is playing and its HUD is up, then settle briefly.
            auto ready_since = std::make_shared<float>(-1.0f);
            b.rpc.AddJob(std::make_unique<WaitJob>(
                r,
                [&b, expected, previous, ready_since](float elapsed) -> std::optional<json> {
                    const auto id = CurrentReplayId(b);
                    const bool right = !id.empty() && (expected.empty() ? id != previous || previous.empty() : _stricmp(id.c_str(), expected.c_str()) == 0);
                    bool hud = false;
                    if (right)
                    {
                        try
                        {
                            b.Viewer();
                            hud = true;
                        }
                        catch (const RpcError&)
                        {
                        }
                    }
                    if (!right || !hud)
                    {
                        *ready_since = -1;
                        return std::nullopt;
                    }
                    if (*ready_since < 0)
                        *ready_since = elapsed;
                    if (elapsed - *ready_since < 0.5f)
                        return std::nullopt;
                    return ReplayInfo(b);
                },
                timeout, "timed out waiting for the replay to load"));
        });

    b.rpc.Register("replay.pause", "Pause or resume playback {paused=true}; verifies the playhead stopped/moved",
                   [&b](const json& p, const Responder& r) {
                       const bool paused = ParamOr<bool>(p, "paused", true);
                       auto viewer = b.Viewer();
                       viewer.SetPausedForScrub(paused ? 1 : 0);
                       auto start = std::make_shared<float>(b.Replay().GetReplayTimeElapsed());
                       b.rpc.AddJob(std::make_unique<WaitJob>(
                           r,
                           [&b, paused, start](float elapsed) -> std::optional<json> {
                               if (elapsed < 0.25f)
                                   return std::nullopt;
                               auto rs = b.Replay();
                               const float now = rs.GetReplayTimeElapsed();
                               const bool moving = std::fabs(now - *start) > 1e-3f;
                               json out = ReplayInfo(b);
                               out["verified"] = paused ? !moving : moving;
                               return out;
                           },
                           2.0f, "pause check timed out"));
                   });

    b.rpc.Register("replay.speed", "Set playback speed {speed} (1 = normal, 0.25 = quarter-speed slow motion)",
                   [&b](const json& p, const Responder& r) {
                       const auto speed = Param<float>(p, "speed");
                       if (speed <= 0 || speed > 16)
                           throw RpcError(rpc::kInvalidParams, "speed must be in (0, 16]");
                       b.Viewer().SetSlomo(speed);
                       b.rpc.AddJob(std::make_unique<WaitJob>(
                           r,
                           [&b](float elapsed) -> std::optional<json> {
                               if (elapsed < 0.05f)
                                   return std::nullopt;
                               return ReplayInfo(b);
                           },
                           2.0f, "speed change timed out"));
                   });

    b.rpc.Register(
        "replay.seek",
        "Go to {frame} exactly and (by default) pause there {pause=true}. Reopens the replay just before the frame "
        "and plays up to it (method=reload, reliable). method=skip|skip_flush are in-place skips that can break the replay",
        [&b](const json& p, const Responder& r) {
            const int target = Param<int>(p, "frame");
            const auto method = ParamOr<std::string>(p, "method", "reload");
            const bool pause = ParamOr<bool>(p, "pause", true);
            const auto timeout = ParamOr<float>(p, "timeout", 45.0f);
            if (b.rpc.HasExclusiveJob())
                throw RpcError(rpc::kBusy, "a scan is running");
            if (target < 0)
                throw RpcError(rpc::kInvalidParams, "frame must be >= 0");

            if (method == "skip" || method == "skip_flush")
            {
                auto rs = b.Replay();
                if (method == "skip")
                    rs.SkipToFrame(target);
                else
                    rs.GetReplay().SkipToFrame(target, 1);
                b.rpc.AddJob(std::make_unique<WaitJob>(
                    r,
                    [&b, target](float) -> std::optional<json> {
                        if (std::abs(b.Replay().GetCurrentReplayFrame() - target) > 2)
                            return std::nullopt;
                        return ReplayInfo(b);
                    },
                    timeout, "in-place skip did not land (the replay may need replay.seek with method=reload)"));
                return;
            }
            if (method != "reload")
                throw RpcError(rpc::kInvalidParams, "method must be reload, skip or skip_flush");

            if (b.last_id.empty())
                b.Remember();
            if (b.last_id.empty())
                throw RpcError(rpc::kNotInReplay, "no replay is open (use replay.open)");
            float speed = 1.0f;
            try
            {
                speed = b.Viewer().GetSlomo();
            }
            catch (const RpcError&)
            {
            }
            if (speed <= 0)
                speed = 1.0f;

            // Land a few seconds early, then play forward to the exact frame.
            const int lead = static_cast<int>(3 * b.last_fps); // reopen lands up to ~1s late; keep margin
            b.Reopen(target - lead);

            struct State
            {
                int phase = 0; // 0: loading, 1: playing up to target
                float ready_at = -1;
                int landed = -1;
            };
            auto st = std::make_shared<State>();
            const std::string id = b.last_id;
            b.rpc.AddJob(std::make_unique<WaitJob>(
                r,
                [&b, st, id, target, pause, speed](float elapsed) -> std::optional<json> {
                    if (st->phase == 0)
                    {
                        if (!b.ReplayReady(id))
                        {
                            st->ready_at = -1;
                            return std::nullopt;
                        }
                        if (st->ready_at < 0)
                            st->ready_at = elapsed;
                        if (elapsed - st->ready_at < 0.3f)
                            return std::nullopt;
                        st->landed = b.Replay().GetCurrentReplayFrame();
                        auto viewer = b.Viewer();
                        viewer.SetSlomo(1.0f);
                        viewer.SetPausedForScrub(0);
                        st->phase = 1;
                    }
                    auto rs = b.Replay();
                    if (rs.GetCurrentReplayFrame() < target)
                        return std::nullopt;
                    auto viewer = b.Viewer();
                    if (pause)
                        viewer.SetPausedForScrub(1);
                    viewer.SetSlomo(speed);
                    json out = ReplayInfo(b);
                    out["target_frame"] = target;
                    out["reopened_at_frame"] = st->landed;
                    return out;
                },
                timeout, "seek timed out (replay did not reload or reach the frame)"));
        });

    b.rpc.Register("replay.wait_until",
                   "Reply once the playhead reaches {frame} (or {time} in replay seconds); {timeout} real seconds",
                   [&b](const json& p, const Responder& r) {
                       const bool by_frame = p.contains("frame");
                       const int frame = by_frame ? Param<int>(p, "frame") : 0;
                       const float time = by_frame ? 0.0f : Param<float>(p, "time");
                       const auto timeout = ParamOr<float>(p, "timeout", 120.0f);
                       b.Replay();
                       b.rpc.AddJob(std::make_unique<WaitJob>(
                           r,
                           [&b, by_frame, frame, time](float) -> std::optional<json> {
                               auto rs = b.Replay();
                               const bool reached = by_frame ? rs.GetCurrentReplayFrame() >= frame
                                                             : rs.GetReplayTimeElapsed() >= time;
                               if (!reached)
                                   return std::nullopt;
                               return ReplayInfo(b);
                           },
                           timeout, "playhead did not reach the target (is the replay paused?)"));
                   });

    b.rpc.Register("replay.scan",
                   "Play the whole replay {speed=4} and report frame times, clock segments and touches",
                   [&b](const json& p, const Responder& r) {
                       b.Replay();
                       if (b.rpc.HasExclusiveJob())
                           throw RpcError(rpc::kBusy, "a scan is already running");
                       const auto speed = ParamOr<float>(p, "speed", 4.0f);
                       const auto timeout = ParamOr<float>(p, "timeout", 900.0f);
                       b.rpc.AddJob(std::make_unique<ScanJob>(b, r, speed, timeout));
                   });
}
