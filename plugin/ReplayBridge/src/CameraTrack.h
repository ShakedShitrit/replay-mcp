#pragma once

// A camera track is a list of keyframes on the replay timeline. It is evaluated
// every frame against the replay time (not wall time), so a clip recorded at
// 0.5x shows exactly the same camera as one recorded at 1x.
//
// Each key places the camera with an anchor (a fixed point, or an offset from
// the ball or a car) and aims it with a look anchor or a fixed rotation. Anchors
// are resolved at the current replay time, so a key "300 uu behind the car"
// follows the car while that key is in effect.

// Angles in degrees.
struct TrackRot
{
    float pitch = 0, yaw = 0, roll = 0;
};

struct TrackAnchor
{
    enum class Kind
    {
        Fixed,
        Ball,
        Car
    };
    Kind kind = Kind::Fixed;
    Vector point{};     // Fixed
    std::string car_id; // Car: player unique id (survives renames)
    std::string label;  // what the caller asked for, for status output
    Vector offset{};
    bool heading = false; // offset is in the target's heading frame (x forward, y right, z up)
    // Last resolved position and heading, used while the target is missing (demolished car).
    std::optional<Vector> last;
    float last_yaw = 0;
};

struct TrackKey
{
    float t = 0; // replay seconds
    TrackAnchor pos;
    std::optional<TrackAnchor> look;
    std::optional<TrackRot> rot;
    std::optional<float> fov;
    float roll = 0;
};

struct CameraTrack
{
    bool active = false;
    // linear | smooth (ease in/out per segment) | spline (Catmull-Rom positions)
    std::string interp = "smooth";
    std::vector<TrackKey> keys; // sorted by t
};
