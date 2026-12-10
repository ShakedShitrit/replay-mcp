#include "pch.h"
#include "Bridge.h"

namespace
{
constexpr float kPi = 3.14159265f;

Vector Add(Vector a, Vector b) { return {a.X + b.X, a.Y + b.Y, a.Z + b.Z}; }
Vector Scale(Vector a, float s) { return {a.X * s, a.Y * s, a.Z * s}; }
Vector Lerp(Vector a, Vector b, float u) { return Add(Scale(a, 1 - u), Scale(b, u)); }

Vector CatmullRom(Vector p0, Vector p1, Vector p2, Vector p3, float u)
{
    const float u2 = u * u, u3 = u2 * u;
    auto c = [&](float a, float b, float c, float d) {
        return 0.5f * (2 * b + (-a + c) * u + (2 * a - 5 * b + 4 * c - d) * u2 + (-a + 3 * b - 3 * c + d) * u3);
    };
    return {c(p0.X, p1.X, p2.X, p3.X), c(p0.Y, p1.Y, p2.Y, p3.Y), c(p0.Z, p1.Z, p2.Z, p3.Z)};
}

float Smooth(float u) { return u * u * (3 - 2 * u); }

// LerpAngle interpolates degrees along the shorter way round.
float LerpAngle(float a, float b, float u)
{
    float d = std::fmod(b - a, 360.0f);
    if (d > 180)
        d -= 360;
    if (d < -180)
        d += 360;
    return a + d * u;
}

TrackRot LookRot(Vector from, Vector to, float roll)
{
    const float dx = to.X - from.X, dy = to.Y - from.Y, dz = to.Z - from.Z;
    return {std::atan2(dz, std::sqrt(dx * dx + dy * dy)) * 180 / kPi, std::atan2(dy, dx) * 180 / kPi, roll};
}

Rotator ToRotator(const TrackRot& r)
{
    auto units = [](float deg) { return static_cast<int>(std::lround(deg / kRotUnitsToDeg)); };
    return {units(r.pitch), units(r.yaw), units(r.roll)};
}

std::string Lower(std::string s)
{
    std::ranges::transform(s, s.begin(), [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
    return s;
}

// ParseTarget fills kind/car_id from "ball" or "car:<player name>".
void ParseTarget(TrackAnchor& a, const std::string& target, const Bridge& b)
{
    a.label = target;
    const auto t = Lower(target);
    if (t == "ball")
        a.kind = TrackAnchor::Kind::Ball;
    else if (t.starts_with("car:"))
    {
        a.kind = TrackAnchor::Kind::Car;
        a.car_id = PriId(b.FindPri(target.substr(4)));
    }
    else
        throw RpcError(rpc::kInvalidParams, "unknown target '" + target + "' (use ball or car:<player>)");
}

// ParseAnchor accepts {x,y,z}, "ball", "car:<player>" or {target, offset?, frame?}.
TrackAnchor ParseAnchor(const json& j, const Bridge& b)
{
    TrackAnchor a;
    if (j.is_string())
        ParseTarget(a, j.get<std::string>(), b);
    else if (j.is_object() && j.contains("target"))
    {
        ParseTarget(a, j.at("target").get<std::string>(), b);
        if (j.contains("offset"))
            a.offset = VecFromJson(j.at("offset"));
        const auto frame = Lower(j.value("frame", std::string("world")));
        if (frame != "world" && frame != "heading")
            throw RpcError(rpc::kInvalidParams, "frame must be world or heading");
        a.heading = frame == "heading";
    }
    else if (j.is_object() && j.contains("x"))
    {
        a.point = VecFromJson(j);
        a.label = "point";
    }
    else
        throw RpcError(rpc::kInvalidParams, "anchor must be {x,y,z}, \"ball\", \"car:<player>\" or {target, offset?, frame?}");
    return a;
}

// Resolve returns the anchor's world position at the current replay frame.
Vector Resolve(TrackAnchor& a, ReplayServerWrapper& rs)
{
    if (a.kind == TrackAnchor::Kind::Fixed)
        return a.point;

    std::optional<Vector> at;
    std::optional<float> yaw;
    if (a.kind == TrackAnchor::Kind::Ball)
    {
        if (auto ball = rs.GetBall(); !ball.IsNull())
        {
            at = ball.GetLocation();
            // The ball has no facing; its heading is the direction it travels.
            const auto v = ball.GetVelocity();
            if (v.X * v.X + v.Y * v.Y > 50.0f * 50.0f)
                yaw = std::atan2(v.Y, v.X);
        }
    }
    else
    {
        for (auto car : rs.GetCars())
            if (!car.IsNull() && PriId(car.GetPRI()) == a.car_id)
            {
                at = car.GetLocation();
                yaw = car.GetRotation().Yaw * kRotUnitsToDeg * kPi / 180;
                break;
            }
    }
    if (yaw)
        a.last_yaw = *yaw;
    if (at)
        a.last = at;
    const Vector base = a.last.value_or(Vector{0, 0, 0});
    if (!a.heading)
        return Add(base, a.offset);
    const float c = std::cos(a.last_yaw), s = std::sin(a.last_yaw);
    const Vector fwd{c, s, 0}, right{-s, c, 0};
    return Add(base, Add(Add(Scale(fwd, a.offset.X), Scale(right, a.offset.Y)), Vector{0, 0, a.offset.Z}));
}

json AnchorToJson(const TrackAnchor& a)
{
    if (a.kind == TrackAnchor::Kind::Fixed)
        return ToJson(a.point);
    return {{"target", a.label}, {"offset", ToJson(a.offset)}, {"frame", a.heading ? "heading" : "world"}};
}
} // namespace

CameraTrack ParseTrack(const json& p, const Bridge& b)
{
    CameraTrack t;
    t.interp = Lower(p.value("interp", std::string("smooth")));
    if (t.interp != "linear" && t.interp != "smooth" && t.interp != "spline")
        throw RpcError(rpc::kInvalidParams, "interp must be linear, smooth or spline");
    const auto& keys = Param<json>(p, "keys");
    if (!keys.is_array() || keys.empty())
        throw RpcError(rpc::kInvalidParams, "keys must be a non-empty array");
    for (const auto& k : keys)
    {
        TrackKey key;
        key.t = Param<float>(k, "t");
        key.pos = ParseAnchor(Param<json>(k, "pos"), b);
        if (k.contains("look"))
            key.look = ParseAnchor(k.at("look"), b);
        else if (k.contains("rot"))
        {
            const auto& r = k.at("rot");
            key.rot = TrackRot{r.value("pitch", 0.0f), r.value("yaw", 0.0f), r.value("roll", 0.0f)};
        }
        else
            throw RpcError(rpc::kInvalidParams, "each key needs look or rot");
        if (k.contains("fov"))
            key.fov = k.at("fov").get<float>();
        key.roll = k.value("roll", 0.0f);
        t.keys.push_back(std::move(key));
    }
    std::ranges::stable_sort(t.keys, {}, &TrackKey::t);
    t.active = true;
    return t;
}

json TrackToJson(const CameraTrack& t)
{
    json keys = json::array();
    for (const auto& k : t.keys)
    {
        json j{{"t", k.t}, {"pos", AnchorToJson(k.pos)}, {"roll", k.roll}};
        if (k.look)
            j["look"] = AnchorToJson(*k.look);
        if (k.rot)
            j["rot"] = {{"pitch", k.rot->pitch}, {"yaw", k.rot->yaw}, {"roll", k.rot->roll}};
        if (k.fov)
            j["fov"] = *k.fov;
        keys.push_back(std::move(j));
    }
    json out{{"active", t.active}, {"interp", t.interp}, {"keys", keys}};
    if (!t.keys.empty())
        out["range"] = {t.keys.front().t, t.keys.back().t};
    return out;
}

void Bridge::ApplyCameraTrack()
{
    if (!camera_track.active || camera_track.keys.empty() || !gw->IsInReplay())
        return;
    auto rs = gw->GetGameEventAsReplay();
    auto cam = gw->GetCamera();
    if (rs.IsNull() || cam.IsNull())
        return;

    // The track drives the free-fly camera; a focus actor would pull it back to a player.
    try
    {
        auto viewer = Viewer();
        if (const auto fly = FlyModeName(viewer); !fly.empty() && viewer.GetCameraMode() != fly)
            viewer.SetCameraMode(fly);
    }
    catch (const RpcError&)
    {
        return; // HUD not ready (mid-reload); try again next frame
    }
    if (cam.GetFocusActor() != "None")
        (void)cam.SetFocusActor("None");

    auto& keys = camera_track.keys;
    const float now = rs.GetReplayTimeElapsed();
    const int n = static_cast<int>(keys.size());
    int i = 0;
    while (i + 1 < n && keys[i + 1].t <= now)
        ++i;
    const int j = std::min(i + 1, n - 1);
    float u = 0;
    if (j != i && keys[j].t > keys[i].t)
        u = std::clamp((now - keys[i].t) / (keys[j].t - keys[i].t), 0.0f, 1.0f);
    const float eased = camera_track.interp == "linear" ? u : Smooth(u);

    Vector pos;
    const Vector pi = Resolve(keys[i].pos, rs), pj = Resolve(keys[j].pos, rs);
    if (camera_track.interp == "spline")
    {
        const Vector p0 = i > 0 ? Resolve(keys[i - 1].pos, rs) : pi;
        const Vector p3 = j + 1 < n ? Resolve(keys[j + 1].pos, rs) : pj;
        pos = CatmullRom(p0, pi, pj, p3, u);
    }
    else
        pos = Lerp(pi, pj, eased);

    const float roll = keys[i].roll + (keys[j].roll - keys[i].roll) * eased;
    TrackRot rot;
    if (keys[i].look && keys[j].look)
    {
        // Blend the aim points, then aim from the blended position: target changes stay smooth.
        const Vector li = Resolve(*keys[i].look, rs), lj = Resolve(*keys[j].look, rs);
        rot = LookRot(pos, Lerp(li, lj, eased), roll);
    }
    else
    {
        auto keyRot = [&](TrackKey& k, Vector kp) {
            return k.rot ? *k.rot : LookRot(kp, Resolve(*k.look, rs), 0);
        };
        const TrackRot a = keyRot(keys[i], pi), c = keyRot(keys[j], pj);
        rot = {LerpAngle(a.pitch, c.pitch, eased), LerpAngle(a.yaw, c.yaw, eased), LerpAngle(a.roll, c.roll, eased) + roll};
    }

    cam.SetLocation(pos);
    cam.SetRotation(ToRotator(rot));
    const auto& fi = keys[i].fov ? keys[i].fov : keys[j].fov;
    const auto& fj = keys[j].fov ? keys[j].fov : keys[i].fov;
    if (fi && fj)
        cam.SetFOV(*fi + (*fj - *fi) * eased);
}
