#include "pch.h"
#include "Scanner.h"

namespace
{
constexpr float kTouchDedupe = 0.15f;    // replay seconds between touches by one player
constexpr float kTouchSpeedWindow = 0.2f; // replay seconds after a touch to measure the ball's exit speed
constexpr float kHeuristicDeltaV = 450;  // uu/s
constexpr float kHeuristicMaxDist = 320; // uu, car centre to ball centre
constexpr float kStallSeconds = 3.0f;    // real seconds without a new frame = end of replay
constexpr float kSeekTimeout = 45.0f;    // reopening a replay takes a few seconds
const float kNaN = std::numeric_limits<float>::quiet_NaN();

float Dist(const Vector& a, const Vector& b)
{
    const float dx = a.X - b.X, dy = a.Y - b.Y, dz = a.Z - b.Z;
    return std::sqrt(dx * dx + dy * dy + dz * dz);
}

float Len(const Vector& v)
{
    return std::sqrt(v.X * v.X + v.Y * v.Y + v.Z * v.Z);
}
} // namespace

ScanJob::ScanJob(Bridge& b, Responder reply, float speed, float timeout_s)
    : b_(b), reply_(std::move(reply)), speed_(std::clamp(speed, 0.25f, 16.0f)), timeout_(timeout_s)
{
    b_.active_scan = this;
    Begin();
}

ScanJob::~ScanJob()
{
    if (b_.active_scan == this)
        b_.active_scan = nullptr;
}

void ScanJob::Begin()
{
    auto rs = b_.Replay();
    auto replay = rs.GetReplay();
    num_frames_ = replay.IsNull() ? 0 : replay.GetNumFrames();
    fps_ = replay.IsNull() ? 30.0f : replay.GetRecordFPS();
    if (num_frames_ <= 0)
        throw RpcError(rpc::kUnavailable, "replay reports no frames");
    if (fps_ <= 0)
        fps_ = 30;
    frame_times_.assign(num_frames_, kNaN);

    if (auto wi = rs.GetWorldInfo(); !wi.IsNull())
        prev_speed_ = wi.GetDemoPlayTimeDilation();
    b_.ReleaseCamera();
    // Rewind by reopening: in-place skips leave the replay without a game event.
    b_.Remember();
    replay_id_ = b_.last_id;
    b_.Reopen(0);
    b_.Log(std::format("scan started: {} frames at {}x", num_frames_, speed_));
}

bool ScanJob::Tick(float real_dt)
{
    if (finished_)
        return true;
    elapsed_ += real_dt;
    if (!b_.gw->IsInReplay() || b_.gw->GetGameEventAsReplay().IsNull())
    {
        // The rewind (and any seek) rebuilds the replay's game event for a moment.
        stall_ += real_dt;
        if (elapsed_ > timeout_ || stall_ > kSeekTimeout)
        {
            Cancel("the replay stopped responding");
            return true;
        }
        return false;
    }
    auto rs = b_.Replay();
    const int frame = rs.GetCurrentReplayFrame();

    if (!running_)
    {
        // Wait for the reopen at the start to finish loading, then play fast.
        if (b_.ReplayReady(replay_id_) && frame >= 0 && frame < 60)
        {
            auto viewer = b_.Viewer();
            viewer.SetPausedForScrub(0);
            viewer.SetSlomo(speed_);
            running_ = true;
            for (auto pri : rs.GetPRIs())
                if (!pri.IsNull())
                    touch_counts_[PriId(pri)] = pri.GetBallTouches();
        }
        else if (elapsed_ > kSeekTimeout)
        {
            Cancel("could not rewind the replay to the start");
            return true;
        }
        return false;
    }

    Sample(real_dt);

    const bool at_end = last_frame_ >= num_frames_ - 2;
    if (at_end || stall_ > kStallSeconds || elapsed_ > timeout_)
    {
        if (max_frame_ < num_frames_ * 0.9)
        {
            Cancel(std::format("scan stopped at frame {}/{} (is the replay paused?)", max_frame_, num_frames_));
            return true;
        }
        Restore();
        finished_ = true;
        reply_.Ok(Result());
        b_.Log(std::format("scan finished in {:.1f}s", elapsed_));
        return true;
    }
    return false;
}

void ScanJob::Sample(float real_dt)
{
    auto rs = b_.Replay();
    const int frame = rs.GetCurrentReplayFrame();
    const float time = rs.GetReplayTimeElapsed();

    if (frame == last_frame_)
    {
        stall_ += real_dt;
        return;
    }
    stall_ = 0;
    if (frame >= 0 && frame < num_frames_ && std::isnan(frame_times_[frame]))
        frame_times_[frame] = time;
    last_frame_ = frame;
    max_frame_ = std::max(max_frame_, frame);
    UpdateClock(frame, rs.GetSecondsRemaining(), rs.GetbOverTime() != 0);

    // Stat signal: a player's touch counter went up.
    for (auto pri : rs.GetPRIs())
    {
        if (pri.IsNull())
            continue;
        const auto id = PriId(pri);
        const int count = pri.GetBallTouches();
        auto it = touch_counts_.find(id);
        if (it != touch_counts_.end() && count > it->second)
            RecordTouch(stat_, pri, pri.GetCar());
        touch_counts_[id] = count;
    }

    // Heuristic signal: the ball's velocity jumped and a car is touching distance away.
    auto ball = rs.GetBall();
    if (ball.IsNull())
    {
        have_prev_vel_ = false;
        return;
    }
    const Vector vel = ball.GetVelocity();
    // Touch events fire before the hit's impulse lands, so a touch's ball speed
    // is the peak over the next moment rather than the speed at the event.
    const float speed_now = Len(vel);
    for (auto* list : {&hook_, &stat_, &heuristic_})
        for (auto it = list->rbegin(); it != list->rend() && time - it->time <= kTouchSpeedWindow; ++it)
            it->ball_speed = std::max(it->ball_speed, speed_now);
    if (have_prev_vel_)
    {
        const Vector dv{vel.X - prev_ball_vel_.X, vel.Y - prev_ball_vel_.Y, vel.Z - prev_ball_vel_.Z};
        if (Len(dv) > kHeuristicDeltaV)
        {
            const Vector ball_loc = ball.GetLocation();
            CarWrapper nearest(0);
            float best = kHeuristicMaxDist;
            for (auto car : rs.GetCars())
            {
                if (car.IsNull())
                    continue;
                if (const float d = Dist(car.GetLocation(), ball_loc); d < best)
                {
                    best = d;
                    nearest = car;
                }
            }
            if (!nearest.IsNull())
                RecordTouch(heuristic_, nearest.GetPRI(), nearest);
        }
    }
    prev_ball_vel_ = vel;
    have_prev_vel_ = true;
}

void ScanJob::OnCarHitBall(CarWrapper car)
{
    if (!running_ || finished_ || car.IsNull())
        return;
    RecordTouch(hook_, car.GetPRI(), car);
}

void ScanJob::RecordTouch(std::vector<TouchRec>& into, PriWrapper pri, CarWrapper car)
{
    if (pri.IsNull())
        return;
    auto rs = b_.Replay();
    TouchRec t{};
    t.frame = rs.GetCurrentReplayFrame();
    t.time = rs.GetReplayTimeElapsed();
    t.player = PriName(pri);
    t.team = pri.GetTeamNum2();
    for (auto it = into.rbegin(); it != into.rend(); ++it)
    {
        if (t.time - it->time > kTouchDedupe)
            break;
        if (it->player == t.player)
            return;
    }
    if (auto ball = rs.GetBall(); !ball.IsNull())
    {
        t.ball = ball.GetLocation();
        t.ball_speed = Len(ball.GetVelocity());
    }
    t.car_z = car.IsNull() ? 0.0f : car.GetLocation().Z;
    into.push_back(std::move(t));
}

void ScanJob::UpdateClock(int frame, int seconds, bool overtime)
{
    if (!segments_.empty())
    {
        auto& cur = segments_.back();
        if (cur.seconds == seconds && cur.overtime == overtime)
        {
            cur.end = std::max(cur.end, frame);
            return;
        }
        cur.end = std::max(cur.start, frame - 1);
    }
    segments_.push_back({seconds, overtime, frame, frame});
}

json ScanJob::Result()
{
    const auto frames_seen = std::ranges::count_if(frame_times_, [](float t) { return !std::isnan(t); });

    // Fill frames the scan skipped by interpolating between seen neighbours.
    int prev = -1;
    for (int i = 0; i < num_frames_; ++i)
    {
        if (std::isnan(frame_times_[i]))
            continue;
        if (prev < 0)
        {
            for (int j = 0; j < i; ++j)
                frame_times_[j] = std::max(0.0f, frame_times_[i] - (i - j) / fps_);
        }
        else if (i - prev > 1)
        {
            const float a = frame_times_[prev], b = frame_times_[i];
            for (int j = prev + 1; j < i; ++j)
                frame_times_[j] = a + (b - a) * (j - prev) / static_cast<float>(i - prev);
        }
        prev = i;
    }
    for (int j = std::max(prev + 1, 0); j < num_frames_; ++j)
        frame_times_[j] = (prev >= 0 ? frame_times_[prev] : 0.0f) + (j - prev) / fps_;

    auto time_at = [&](int f) { return frame_times_[std::clamp(f, 0, num_frames_ - 1)]; };

    json segs = json::array();
    for (const auto& s : segments_)
        segs.push_back({{"seconds_remaining", s.seconds},
                        {"overtime", s.overtime},
                        {"start_frame", s.start},
                        {"end_frame", s.end},
                        {"start_time", time_at(s.start)},
                        {"end_time", time_at(s.end)}});
    if (!segments_.empty())
    {
        segs.back()["end_frame"] = num_frames_ - 1;
        segs.back()["end_time"] = time_at(num_frames_ - 1);
    }

    const char* source = "none";
    const std::vector<TouchRec>* chosen = nullptr;
    if (!hook_.empty())
        source = "hook", chosen = &hook_;
    else if (!stat_.empty())
        source = "stat", chosen = &stat_;
    else if (!heuristic_.empty())
        source = "heuristic", chosen = &heuristic_;

    json touches = json::array();
    float overtime_start = 0;
    if (chosen)
    {
        for (const auto& t : *chosen)
        {
            touches.push_back({{"frame", t.frame},
                               {"time", t.time},
                               {"player", t.player},
                               {"team", t.team},
                               {"ball_z", t.ball.Z},
                               {"car_z", t.car_z},
                               {"ball_speed_kph", t.ball_speed * kUuPerSecToKph},
                               {"ball_pos", ToJson(t.ball)}});
            if (overtime_start == 0)
            {
                for (const auto& s : segments_)
                    if (s.overtime && t.frame >= s.start && t.frame <= s.end)
                        overtime_start = t.time;
            }
        }
    }

    json out{
        {"frame_times", frame_times_},
        {"clock_segments", segs},
        {"touches", touches},
        {"diagnostics",
         {{"touch_source", source},
          {"touch_counts", {{"hook", hook_.size()}, {"stat", stat_.size()}, {"heuristic", heuristic_.size()}}},
          {"frames_seen", frames_seen},
          {"max_frame", max_frame_},
          {"num_frames", num_frames_},
          {"real_seconds", elapsed_},
          {"speed", speed_}}},
    };
    if (overtime_start > 0)
        out["overtime_start"] = overtime_start;
    return out;
}

void ScanJob::Restore()
{
    try
    {
        auto viewer = b_.Viewer();
        viewer.SetSlomo(prev_speed_);
        viewer.SetPausedForScrub(1);
    }
    catch (const RpcError&)
    {
    }
}

void ScanJob::Cancel(const std::string& reason)
{
    if (finished_)
        return;
    finished_ = true;
    Restore();
    reply_.Fail(rpc::kUnavailable, "scan aborted: " + reason);
}
