#pragma once

#include "Dispatcher.h"
#include "Reflection.h"
#include "CameraTrack.h"

class PipeServer;
class ScanJob;

// Rotations cross the wire in degrees; Unreal uses 65536 units per turn.
constexpr float kRotUnitsToDeg = 360.0f / 65536.0f;
constexpr float kUuPerSecToKph = 0.036f;

// CameraHold pins the replay camera to a pose, re-applied every frame.
struct CameraHold
{
    bool active = false;
    std::optional<Vector> location;
    std::optional<Rotator> rotation;
    std::optional<float> fov;
};

// Bridge is the context every handler works with. Game thread only.
struct Bridge
{
    std::shared_ptr<GameWrapper> gw;
    std::shared_ptr<CVarManagerWrapper> cv;
    Dispatcher& rpc;
    PipeServer* server = nullptr;

    CameraHold camera_hold;
    // A keyframed camera track; while active it overrides the hold.
    CameraTrack camera_track;
    bool telemetry_on = false;
    bool telemetry_changes_only = false;
    int telemetry_last_frame = -1;
    Reflection reflection;
    // Reflect returns the initialised reflection layer or throws kUnavailable.
    Reflection& Reflect();
    ScanJob* active_scan = nullptr;

    // The last healthy replay seen. Seeking reopens this file (in-place skips
    // leave the replay without a game event), so it must survive a reload.
    std::string last_file;
    // Map to show the replay on ("" = the replay's own); reopens keep it.
    std::string map_override;
    std::string last_id;
    float last_fps = 30.0f;
    // Remember records the open replay's file/id/fps; called when a replay appears.
    void Remember();
    // ReplayReady reports whether replay `id` (any, if empty) is fully playing:
    // game event present, ids match, viewer data available.
    [[nodiscard]] bool ReplayReady(const std::string& id) const;
    // Reopen restarts the remembered replay at `frame` (as start time frame/fps).
    void Reopen(int frame) const;
    // Display-name overrides by player unique id, re-applied whenever nameplates refresh.
    std::map<std::string, std::string> renames;
    // Names before the first rename, so restoring doesn't read back the overridden name.
    std::map<std::string, std::string> original_names;
    // Hidden HUD parts requested through hud.set; reopens (seeks) rebuild the HUD visible,
    // so KeepHud re-applies this to each new HUD. Empty = nothing hidden.
    json hud_state;
    uintptr_t hud_applied_to = 0;
    // Replay FX the caller set (control name -> value). A reopen resets the game's FX, so
    // KeepFx re-applies these to each new HUD. Empty = nothing overridden.
    json fx_state;
    uintptr_t fx_applied_to = 0;
    int fx_retry_wait = 0; // ticks to wait before the next re-apply attempt
    int fx_attempts = 0;   // failed re-apply attempts for the current HUD

    // Replay returns the playing replay or throws kNotInReplay.
    ReplayServerWrapper Replay() const;
    // Viewer returns the replay viewer data (speed, pause, HUD, camera mode) or throws.
    ReplayViewerDataWrapper Viewer() const;
    // Camera returns the active camera or throws.
    CameraWrapper Camera() const;
    // FindPri finds a player by name (case-insensitive) or throws kInvalidParams.
    PriWrapper FindPri(const std::string& name) const;

    void Emit(const std::string& event, json data) const;
    void Log(const std::string& msg) const;
    // Trail appends a timestamped line to <bakkesmod data>/replaybridge/trail.log and closes the file again,
    // so it survives a crash: after one, the last line says what the plugin was doing (BUG-0001).
    void Trail(const std::string& msg) const;
    mutable int reload_count = 0; // replay (re)loads started by the plugin
    void ApplyCameraHold();
    void ApplyCameraTrack();
    // ReleaseCamera drops the hold and undoes the FOV lock a held fov leaves behind.
    void ReleaseCamera();
    void ApplyRenames();
};

// FlyModeName finds the replay's free-fly camera mode among the viewer's modes.
std::string FlyModeName(ReplayViewerDataWrapper& viewer);
// ParseTrack validates camera.track.set params (keys, interp) into an active track.
CameraTrack ParseTrack(const json& p, const Bridge& b);
json TrackToJson(const CameraTrack& t);

// ReplayInfo describes the open replay: ids, length, playhead, clock, speed, score.
json ReplayInfo(const Bridge& b);
std::wstring Utf8ToWide(const std::string& s);

json ToJson(const Vector& v);
// RenderedFov is the FOV the game draws with: a locked FOV overrides the POV's.
float RenderedFov(CameraWrapper cam);
json RotToJson(const Rotator& r);
Vector VecFromJson(const json& j);
Rotator RotFromJson(const json& j);
std::string PriName(PriWrapper pri);
std::string PriId(PriWrapper pri);
json PriToJson(PriWrapper pri);

// Param helpers that throw kInvalidParams with a clear message.
template <typename T>
T Param(const json& params, const char* key)
{
    if (!params.contains(key))
        throw RpcError(rpc::kInvalidParams, std::string("missing param: ") + key);
    return params.at(key).get<T>();
}

template <typename T>
T ParamOr(const json& params, const char* key, T fallback)
{
    return params.contains(key) && !params.at(key).is_null() ? params.at(key).get<T>() : fallback;
}

void RegisterReplayHandlers(Bridge& b);
void RegisterSceneHandlers(Bridge& b);
void RegisterCameraHandlers(Bridge& b);
void RegisterMiscHandlers(Bridge& b);
void RegisterDebugHandlers(Bridge& b);
void RegisterFxHandlers(Bridge& b);
void RegisterTelemetryHandlers(Bridge& b);
void TelemetryTick(Bridge& b);
// KeepHud re-applies hud_state once a reopened replay has a new HUD.
void KeepHud(Bridge& b);
// KeepFx re-applies fx_state once a reopened replay has a new HUD.
void KeepFx(Bridge& b);
// HudAddress identifies the current replay HUD; it changes whenever the replay is reopened.
uintptr_t HudAddress(const Bridge& b);
void TelemetryTouch(Bridge& b, CarWrapper car);
double WallMs();
// WaitForDebugScans blocks (up to 30 s) until background memory scans finish.
void WaitForDebugScans();
