#pragma once

#include "Bridge.h"

// ScanJob plays the open replay from the start (fast) and records what the
// .replay header lacks: frame → time, clock segments, and ball touches.
//
// Touches are gathered from three independent signals, because which ones fire
// during replay playback can change with game updates:
//   hook      - Car_TA.OnHitBall events
//   stat      - per-player BallTouches counter increments
//   heuristic - sudden ball velocity change with a car close by
// The first non-empty source (in that order) is reported; counts for all three
// are returned as diagnostics.
class ScanJob final : public Job
{
public:
    ScanJob(Bridge& b, Responder reply, float speed, float timeout_s);
    ~ScanJob() override;

    bool Tick(float real_dt) override;
    void Cancel(const std::string& reason) override;
    [[nodiscard]] bool Exclusive() const override { return true; }

    // OnCarHitBall is called from the OnHitBall hook while this scan is active.
    void OnCarHitBall(CarWrapper car);

private:
    struct TouchRec
    {
        int frame;
        float time;
        std::string player;
        int team;
        Vector ball;
        float car_z;
        float ball_speed;
    };
    struct Segment
    {
        int seconds;
        bool overtime;
        int start;
        int end;
    };

    void Begin();
    void Sample(float real_dt);
    void RecordTouch(std::vector<TouchRec>& into, PriWrapper pri, CarWrapper car);
    void UpdateClock(int frame, int seconds, bool overtime);
    json Result();
    void Restore();

    Bridge& b_;
    Responder reply_;
    float speed_;
    float timeout_;
    float elapsed_ = 0;
    float stall_ = 0;
    float prev_speed_ = 1;
    bool running_ = false;
    std::string replay_id_;
    bool finished_ = false;

    int num_frames_ = 0;
    float fps_ = 30;
    int last_frame_ = -1;
    int max_frame_ = -1;
    std::vector<float> frame_times_;
    std::vector<Segment> segments_;

    std::vector<TouchRec> hook_, stat_, heuristic_;
    std::unordered_map<std::string, int> touch_counts_;
    bool have_prev_vel_ = false;
    Vector prev_ball_vel_;
};
