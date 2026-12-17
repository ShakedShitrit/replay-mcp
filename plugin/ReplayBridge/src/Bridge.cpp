#include "pch.h"
#include "Bridge.h"
#include "PipeServer.h"

namespace
{
std::string Lower(std::string s)
{
    std::ranges::transform(s, s.begin(), [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
    return s;
}
} // namespace

ReplayServerWrapper Bridge::Replay() const
{
    if (!gw->IsInReplay())
        throw RpcError(rpc::kNotInReplay, "no replay is open (use replay.open)");
    auto rs = gw->GetGameEventAsReplay();
    if (rs.IsNull())
        throw RpcError(rpc::kNotInReplay, "replay is still loading");
    return rs;
}

ReplayViewerDataWrapper Bridge::Viewer() const
{
    // Deliberately doesn't require the game event: pause/speed/HUD must keep
    // working while a replay is (re)loading or in a degraded state.
    if (!gw->IsInReplay())
        throw RpcError(rpc::kNotInReplay, "no replay is open (use replay.open)");
    auto pc = gw->GetPlayerController();
    if (pc.IsNull())
        throw RpcError(rpc::kUnavailable, "no player controller");
    auto hud = pc.GetSpectatorHud();
    if (hud.IsNull())
        throw RpcError(rpc::kUnavailable, "replay HUD not ready");
    auto viewer = hud.GetViewerData();
    if (!viewer)
        throw RpcError(rpc::kUnavailable, "replay viewer data not ready");
    return viewer;
}

CameraWrapper Bridge::Camera() const
{
    auto cam = gw->GetCamera();
    if (cam.IsNull())
        throw RpcError(rpc::kUnavailable, "no camera");
    return cam;
}

PriWrapper Bridge::FindPri(const std::string& name) const
{
    auto rs = Replay();
    const auto want = Lower(name);
    std::vector<std::string> names;
    for (auto pri : rs.GetPRIs())
    {
        if (pri.IsNull())
            continue;
        const auto n = PriName(pri);
        if (Lower(n) == want)
            return pri;
        names.push_back(n);
    }
    std::string list;
    for (const auto& n : names)
        list += (list.empty() ? "" : ", ") + n;
    throw RpcError(rpc::kInvalidParams, std::format("no player named '{}' (players: {})", name, list));
}

Reflection& Bridge::Reflect()
{
    if (!reflection.Ready())
    {
        std::string error;
        if (!reflection.Init(error))
            throw RpcError(rpc::kUnavailable, "reflection unavailable: " + error);
    }
    return reflection;
}

void Bridge::Remember()
{
    if (!gw->IsInReplay())
        return;
    auto rs = gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return;
    auto r = rs.GetReplay();
    if (r.IsNull())
        return;
    last_id = r.GetId().ToString();
    last_file = r.GetFilePath().ToString();
    last_fps = r.GetRecordFPS() > 0 ? r.GetRecordFPS() : 30.0f;
}

bool Bridge::ReplayReady(const std::string& id) const
{
    if (!gw->IsInReplay())
        return false;
    auto rs = gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return false;
    auto r = rs.GetReplay();
    if (r.IsNull())
        return false;
    if (!id.empty() && _stricmp(r.GetId().ToString().c_str(), id.c_str()) != 0)
        return false;
    try
    {
        Viewer();
    }
    catch (const RpcError&)
    {
        return false;
    }
    return true;
}

void Bridge::Reopen(int frame) const
{
    if (last_file.empty())
        throw RpcError(rpc::kNotInReplay, "no replay file known (use replay.open first)");
    const float start = std::max(0, frame) / last_fps;
    Trail(std::format("reload #{} begin: frame {} map_override '{}'", ++reload_count, frame, map_override));
    if (map_override.empty())
    {
        gw->PlayReplayFromTime(Utf8ToWide(last_file), start);
        return;
    }
    auto manager = gw->GetReplayManagerWrapper();
    if (!manager)
        throw RpcError(rpc::kUnavailable, "replay manager not available");
    manager.PlayReplayFile(last_file, map_override, start);
}

void Bridge::Emit(const std::string& event, json data) const
{
    if (!server)
        return;
    json msg{{"jsonrpc", "2.0"}, {"method", "event"}, {"params", {{"event", event}, {"data", std::move(data)}}}};
    server->Broadcast(msg.dump(-1, ' ', false, json::error_handler_t::replace));
}

void Bridge::Log(const std::string& msg) const
{
    cv->log("[ReplayBridge] " + msg);
}

void Bridge::Trail(const std::string& msg) const
{
    try
    {
        const auto dir = gw->GetDataFolder() / "replaybridge";
        std::error_code ec;
        std::filesystem::create_directories(dir, ec);
        std::ofstream out(dir / "trail.log", std::ios::app);
        const auto now = std::chrono::system_clock::now();
        const auto ms = std::chrono::duration_cast<std::chrono::milliseconds>(now.time_since_epoch()).count() % 1000;
        const auto t = std::chrono::system_clock::to_time_t(now);
        std::tm tm{};
        localtime_s(&tm, &t);
        out << std::format("[{:02}:{:02}:{:02}.{:03}] {}\n", tm.tm_hour, tm.tm_min, tm.tm_sec, ms, msg);
    }
    catch (...)
    {
    }
}

void Bridge::ApplyCameraHold()
{
    // Not while a replay is loading: the camera objects are being rebuilt (BUG-0001 H4).
    if ((camera_track.active || camera_hold.active) && !ReplayReady(""))
        return;
    if (camera_track.active)
    {
        ApplyCameraTrack();
        return;
    }
    if (!camera_hold.active || !gw->IsInReplay())
        return;
    auto cam = gw->GetCamera();
    if (cam.IsNull())
        return;
    if (camera_hold.location)
        cam.SetLocation(*camera_hold.location);
    if (camera_hold.rotation)
        cam.SetRotation(*camera_hold.rotation);
    if (camera_hold.fov)
        cam.SetFOV(*camera_hold.fov);
}

void Bridge::ReleaseCamera()
{
    if ((camera_hold.fov || camera_track.active) && gw->IsInReplay())
        if (auto cam = gw->GetCamera(); !cam.IsNull())
            cam.SetLockedFOV(false);
    camera_hold = {};
    camera_track = {};
}

float RenderedFov(CameraWrapper cam)
{
    return cam.GetbLockedFOV() ? cam.GetLockedFOV() : cam.GetPOV().FOV;
}

void Bridge::ApplyRenames()
{
    if (renames.empty() || !gw->IsInReplay())
        return;
    auto rs = gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return;
    for (auto pri : rs.GetPRIs())
    {
        if (pri.IsNull())
            continue;
        if (auto it = renames.find(PriId(pri)); it != renames.end())
            (void)pri.ChangeNameForScoreboardAndNameplateInReplay(it->second);
    }
}

std::wstring Utf8ToWide(const std::string& s)
{
    if (s.empty())
        return {};
    const int n = MultiByteToWideChar(CP_UTF8, 0, s.data(), static_cast<int>(s.size()), nullptr, 0);
    std::wstring out(n, L'\0');
    MultiByteToWideChar(CP_UTF8, 0, s.data(), static_cast<int>(s.size()), out.data(), n);
    return out;
}

json ToJson(const Vector& v)
{
    return {{"x", v.X}, {"y", v.Y}, {"z", v.Z}};
}

json RotToJson(const Rotator& r)
{
    return {{"pitch", r.Pitch * kRotUnitsToDeg}, {"yaw", r.Yaw * kRotUnitsToDeg}, {"roll", r.Roll * kRotUnitsToDeg}};
}

Vector VecFromJson(const json& j)
{
    return {j.at("x").get<float>(), j.at("y").get<float>(), j.at("z").get<float>()};
}

Rotator RotFromJson(const json& j)
{
    auto units = [&](const char* k) {
        return static_cast<int>(std::lround(j.value(k, 0.0f) / kRotUnitsToDeg));
    };
    return {units("pitch"), units("yaw"), units("roll")};
}

std::string PriName(PriWrapper pri)
{
    return pri.IsNull() ? "" : pri.GetPlayerName().ToString();
}

std::string PriId(PriWrapper pri)
{
    if (pri.IsNull())
        return "";
    // Bots share an empty unique id; their names are unique within a match.
    return pri.GetbBot() ? "Bot|" + PriName(pri) : pri.GetUniqueIdWrapper().GetIdString();
}

json PriToJson(PriWrapper pri)
{
    return {
        {"name", PriName(pri)},
        {"id", PriId(pri)},
        {"team", pri.GetTeamNum2()},
        {"score", pri.GetMatchScore()},
        {"goals", pri.GetMatchGoals()},
        {"spectator", pri.IsSpectator()},
    };
}
