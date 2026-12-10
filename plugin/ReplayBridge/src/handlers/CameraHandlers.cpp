#include "pch.h"
#include "Bridge.h"

namespace
{
json CameraState(const Bridge& b)
{
    auto cam = b.Camera();
    const auto pov = cam.GetPOV();
    json out{{"location", ToJson(pov.location)},
             {"rotation", RotToJson(pov.rotation)},
             {"fov", RenderedFov(cam)},
             {"state", cam.GetCameraState()},
             {"focus", cam.GetFocusActor()},
             {"hold", b.camera_hold.active},
             {"track", b.camera_track.active}};
    try
    {
        out["mode"] = b.Viewer().GetCameraMode();
    }
    catch (const RpcError&)
    {
    }
    return out;
}

} // namespace

std::string FlyModeName(ReplayViewerDataWrapper& viewer)
{
    for (const auto& m : viewer.GetCameraModes())
    {
        std::string lower = m.name;
        std::ranges::transform(lower, lower.begin(), [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
        if (lower.find("fly") != std::string::npos)
            return m.name;
    }
    return "";
}
void RegisterCameraHandlers(Bridge& b)
{
    b.rpc.Register("camera.get", "Current camera pose (location, rotation in degrees, fov), state, focus and mode",
                   [&b](const json&, const Responder& r) { r.Ok(CameraState(b)); });

    b.rpc.Register("camera.modes", "Replay camera modes the viewer offers",
                   [&b](const json&, const Responder& r) {
                       auto viewer = b.Viewer();
                       json modes = json::array();
                       for (const auto& m : viewer.GetCameraModes())
                           modes.push_back({{"name", m.name}, {"label", m.label}, {"disabled", m.disabled}});
                       r.Ok({{"current", viewer.GetCameraMode()}, {"default", viewer.GetDefaultCameraMode()}, {"modes", modes}});
                   });

    b.rpc.Register("camera.mode", "Switch replay camera mode {mode} (see camera.modes); releases any camera hold",
                   [&b](const json& p, const Responder& r) {
                       const auto mode = Param<std::string>(p, "mode");
                       b.ReleaseCamera();
                       b.Viewer().SetCameraMode(mode);
                       r.Ok(CameraState(b));
                   });

    b.rpc.Register(
        "camera.set",
        "Place the camera {location?, rotation? (degrees), fov?, hold=true}. Switches to the fly camera; "
        "with hold the pose is re-applied every frame until camera.release",
        [&b](const json& p, const Responder& r) {
            auto viewer = b.Viewer();
            if (const auto fly = FlyModeName(viewer); !fly.empty() && viewer.GetCameraMode() != fly)
                viewer.SetCameraMode(fly);
            // With a focus actor the fly camera keeps re-placing itself around that
            // player, overriding any pose we set.
            if (p.contains("location") || p.contains("rotation") || p.contains("look_at"))
                (void)b.Camera().SetFocusActor("None");

            CameraHold hold;
            hold.active = ParamOr<bool>(p, "hold", true);
            if (p.contains("location"))
                hold.location = VecFromJson(p["location"]);
            if (p.contains("rotation"))
                hold.rotation = RotFromJson(p["rotation"]);
            if (p.contains("fov"))
                hold.fov = p["fov"].get<float>();
            if (p.contains("look_at"))
            {
                // Aim from the (new or current) location at a world point.
                const Vector from = hold.location ? *hold.location : b.Camera().GetLocation();
                const Vector to = VecFromJson(p["look_at"]);
                const float dx = to.X - from.X, dy = to.Y - from.Y, dz = to.Z - from.Z;
                const float pitch = std::atan2(dz, std::sqrt(dx * dx + dy * dy)) * 180.0f / 3.14159265f;
                const float yaw = std::atan2(dy, dx) * 180.0f / 3.14159265f;
                hold.rotation = RotFromJson({{"pitch", pitch}, {"yaw", yaw}, {"roll", 0}});
            }
            b.camera_hold = hold;
            b.camera_hold.active = true;
            b.ApplyCameraHold();
            b.camera_hold.active = hold.active;
            r.Ok(CameraState(b));
        });

    b.rpc.Register(
        "camera.track.set",
        "Drive the camera with keyframes on the replay timeline {keys: [{t (replay s), pos, look | rot, fov?, roll?}], "
        "interp: linear|smooth|spline}. pos/look: {x,y,z} | \"ball\" | \"car:<player>\" | {target, offset, frame: world|heading}. "
        "Replaces any hold; camera.release or camera.mode ends it",
        [&b](const json& p, const Responder& r) {
            auto track = ParseTrack(p, b);
            b.ReleaseCamera();
            b.camera_track = std::move(track);
            b.ApplyCameraTrack();
            auto out = TrackToJson(b.camera_track);
            out["camera"] = CameraState(b);
            r.Ok(out);
        });

    b.rpc.Register("camera.track.get", "The loaded camera track, if any",
                   [&b](const json&, const Responder& r) { r.Ok(TrackToJson(b.camera_track)); });

    b.rpc.Register("camera.release", "Stop holding the camera pose or playing a camera track", [&b](const json&, const Responder& r) {
        b.ReleaseCamera();
        r.Ok(CameraState(b));
    });

    b.rpc.Register("camera.focus", "Follow a player with the player camera {player}",
                   [&b](const json& p, const Responder& r) {
                       auto pri = b.FindPri(Param<std::string>(p, "player"));
                       b.ReleaseCamera();
                       auto cam = b.Camera();
                       cam.SetCameraState("PlayerView");
                       const bool ok = cam.SetFocusActor("Player_" + PriId(pri));
                       auto out = CameraState(b);
                       out["focused"] = ok;
                       r.Ok(out);
                   });

    b.rpc.Register("camera.player_settings",
                   "Override a player's camera settings {player, fov?, distance?, height?, pitch?, stiffness?, swivel_speed?, transition_speed?}",
                   [&b](const json& p, const Responder& r) {
                       auto pri = b.FindPri(Param<std::string>(p, "player"));
                       auto persistent = pri.GetPersistentCamera();
                       if (persistent.IsNull())
                           throw RpcError(rpc::kUnavailable, "player has no camera settings actor");
                       auto s = pri.GetCameraSettings();
                       s.FOV = ParamOr<float>(p, "fov", s.FOV);
                       s.Distance = ParamOr<float>(p, "distance", s.Distance);
                       s.Height = ParamOr<float>(p, "height", s.Height);
                       s.Pitch = ParamOr<float>(p, "pitch", s.Pitch);
                       s.Stiffness = ParamOr<float>(p, "stiffness", s.Stiffness);
                       s.SwivelSpeed = ParamOr<float>(p, "swivel_speed", s.SwivelSpeed);
                       s.TransitionSpeed = ParamOr<float>(p, "transition_speed", s.TransitionSpeed);
                       persistent.SetProfileSettings(s);
                       r.Ok({{"fov", s.FOV}, {"distance", s.Distance}, {"height", s.Height}, {"pitch", s.Pitch},
                             {"stiffness", s.Stiffness}, {"swivel_speed", s.SwivelSpeed}, {"transition_speed", s.TransitionSpeed}});
                   });
}
