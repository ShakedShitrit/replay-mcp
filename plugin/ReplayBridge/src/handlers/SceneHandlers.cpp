#include "pch.h"
#include "Bridge.h"

namespace
{
json CameraJson(const Bridge& b)
{
    auto cam = b.gw->GetCamera();
    if (cam.IsNull())
        return nullptr;
    const auto pov = cam.GetPOV();
    return {{"location", ToJson(pov.location)},
            {"rotation", RotToJson(pov.rotation)},
            {"fov", RenderedFov(cam)},
            {"state", cam.GetCameraState()},
            {"focus", cam.GetFocusActor()}};
}

json CarJson(CarWrapper car)
{
    auto pri = car.GetPRI();
    json j{
        {"player", PriName(pri)},
        {"player_id", PriId(pri)},
        {"team", car.GetTeamNum2()},
        {"location", ToJson(car.GetLocation())},
        {"rotation", RotToJson(car.GetRotation())},
        {"velocity", ToJson(car.GetVelocity())},
        {"supersonic", car.GetbSuperSonic() != 0},
        {"on_ground", car.IsOnGround()},
        {"hidden", car.GetbHidden() != 0},
    };
    if (auto boost = car.GetBoostComponent(); !boost.IsNull())
        j["boost"] = boost.GetCurrentBoostAmount();
    return j;
}
} // namespace

void RegisterSceneHandlers(Bridge& b)
{
    b.rpc.Register("scene.snapshot", "Everything at the playhead: clock, ball, cars, players, camera",
                   [&b](const json&, const Responder& r) {
                       auto rs = b.Replay();
                       json out{
                           {"replay", ReplayInfo(b)},
                           {"camera", CameraJson(b)},
                           {"screen", {{"width", b.gw->GetScreenSize().X}, {"height", b.gw->GetScreenSize().Y}}},
                       };
                       if (auto ball = rs.GetBall(); !ball.IsNull())
                       {
                           const auto vel = ball.GetVelocity();
                           out["ball"] = {
                               {"location", ToJson(ball.GetLocation())},
                               {"velocity", ToJson(vel)},
                               {"rotation", RotToJson(ball.GetRotation())},
                               {"speed_kph", std::sqrt(vel.X * vel.X + vel.Y * vel.Y + vel.Z * vel.Z) * kUuPerSecToKph},
                               {"hidden", ball.GetbHidden() != 0},
                           };
                       }
                       json cars = json::array();
                       for (auto car : rs.GetCars())
                           if (!car.IsNull())
                               cars.push_back(CarJson(car));
                       out["cars"] = cars;
                       json players = json::array();
                       for (auto pri : rs.GetPRIs())
                           if (!pri.IsNull())
                               players.push_back(PriToJson(pri));
                       out["players"] = players;
                       r.Ok(out);
                   });
}
