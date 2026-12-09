#include "pch.h"
#include "Bridge.h"

// Telemetry: while enabled, every rendered frame is pushed to clients as a
// "telemetry" event (playhead, camera, ball, cars), and ball touches as "touch"
// events. Samples carry the system wall clock (unix ms, sub-ms precision) so the
// recorder can map game frames onto video time.

double WallMs()
{
    FILETIME ft;
    GetSystemTimePreciseAsFileTime(&ft);
    ULARGE_INTEGER t;
    t.LowPart = ft.dwLowDateTime;
    t.HighPart = ft.dwHighDateTime;
    // FILETIME: 100 ns ticks since 1601-01-01.
    return static_cast<double>(t.QuadPart - 116444736000000000ULL) / 10000.0;
}

namespace
{
json Vec(const Vector& v)
{
    return json::array({v.X, v.Y, v.Z});
}

json Rot(const Rotator& r)
{
    return json::array({r.Pitch * kRotUnitsToDeg, r.Yaw * kRotUnitsToDeg, r.Roll * kRotUnitsToDeg});
}
} // namespace

void TelemetryTick(Bridge& b)
{
    if (!b.telemetry_on || !b.gw->IsInReplay())
        return;
    auto rs = b.gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return;
    const int frame = rs.GetCurrentReplayFrame();
    if (b.telemetry_changes_only && frame == b.telemetry_last_frame)
        return;
    b.telemetry_last_frame = frame;

    json s{{"wall", WallMs()}, {"frame", frame}, {"time", rs.GetReplayTimeElapsed()}};
    if (auto wi = rs.GetWorldInfo(); !wi.IsNull())
        s["speed"] = wi.GetDemoPlayTimeDilation();
    s["clock"] = rs.GetSecondsRemaining();
    if (auto cam = b.gw->GetCamera(); !cam.IsNull())
    {
        const auto pov = cam.GetPOV();
        s["cam"] = {{"loc", Vec(pov.location)}, {"rot", Rot(pov.rotation)}, {"fov", RenderedFov(cam)}};
        // Alternative camera readings, for diagnosing overlay mismatches (debug only).
        if (auto dbg = b.cv->getCvar("replaybridge_debug"); dbg && dbg.getBoolValue())
            s["cam_dbg"] = {{"loc", Vec(cam.GetLocation())}, {"rot", Rot(cam.GetRotation())},
                            {"cam_rot", Rot(cam.GetCameraRotation())}, {"fov_get", cam.GetFOV()},
                            {"fov_angle", cam.GetFOVAngle()}, {"pov_fov", pov.FOV},
                            {"locked", cam.GetbLockedFOV() != 0}, {"locked_fov", cam.GetLockedFOV()},
                            {"state", cam.GetCameraState()}};
    }
    if (auto ball = rs.GetBall(); !ball.IsNull())
    {
        // Ball size differs per mode (Dropshot's is bigger); prefer the drawn size.
        const float visual = ball.GetVisualRadius();
        s["ball"] = {{"loc", Vec(ball.GetLocation())}, {"vel", Vec(ball.GetVelocity())}, {"hidden", ball.GetbHidden() != 0},
                     {"radius", visual > 0 ? visual : ball.GetRadius()}};
    }
    json cars = json::array();
    for (auto car : rs.GetCars())
    {
        if (car.IsNull())
            continue;
        json c{{"player", PriName(car.GetPRI())},
               {"team", car.GetTeamNum2()},
               {"loc", Vec(car.GetLocation())},
               {"rot", Rot(car.GetRotation())},
               {"vel", Vec(car.GetVelocity())},
               {"supersonic", car.GetbSuperSonic() != 0},
               {"ground", car.IsOnGround()}};
        if (auto boost = car.GetBoostComponent(); !boost.IsNull())
            c["boost"] = boost.GetCurrentBoostAmount();
        cars.push_back(std::move(c));
    }
    s["cars"] = std::move(cars);
    b.Emit("telemetry", std::move(s));
}

void TelemetryTouch(Bridge& b, CarWrapper car)
{
    if (!b.telemetry_on || car.IsNull() || !b.gw->IsInReplay())
        return;
    auto rs = b.gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return;
    json e{{"wall", WallMs()}, {"frame", rs.GetCurrentReplayFrame()}, {"player", PriName(car.GetPRI())}, {"team", car.GetTeamNum2()}};
    if (auto ball = rs.GetBall(); !ball.IsNull())
        e["ball"] = Vec(ball.GetLocation());
    b.Emit("touch", std::move(e));
}

void RegisterTelemetryHandlers(Bridge& b)
{
    b.rpc.Register("telemetry.start", "Stream a 'telemetry' event every frame (and 'touch' events) {changes_only=false}",
                   [&b](const json& p, const Responder& r) {
                       b.telemetry_on = true;
                       b.telemetry_changes_only = ParamOr<bool>(p, "changes_only", false);
                       b.telemetry_last_frame = -1;
                       r.Ok({{"wall", WallMs()}});
                   });
    b.rpc.Register("telemetry.stop", "Stop the telemetry stream", [&b](const json&, const Responder& r) {
        b.telemetry_on = false;
        r.Ok({{"wall", WallMs()}});
    });
    b.rpc.Register("clock.now", "Plugin wall clock (unix ms) for sync checks", [](const json&, const Responder& r) { r.Ok({{"wall", WallMs()}}); });
}
