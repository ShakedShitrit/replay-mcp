#include "pch.h"
#include "ReplayBridge.h"
#include "Scanner.h"

BAKKESMOD_PLUGIN(ReplayBridgePlugin, "ReplayBridge - replay control for replay-mcp", REPLAYBRIDGE_VERSION, PLUGINTYPE_REPLAY)

namespace
{
constexpr wchar_t kPipeName[] = L"\\\\.\\pipe\\replaybridge";
constexpr float kCloseDebounceSeconds = 15.0f; // longer than a reopen-based seek
}

void ReplayBridgePlugin::onLoad()
{
    alive_ = std::make_shared<bool>(true);
    bridge_ = std::make_unique<Bridge>(Bridge{gameWrapper, cvarManager, dispatcher_});

    RegisterReplayHandlers(*bridge_);
    RegisterSceneHandlers(*bridge_);
    RegisterCameraHandlers(*bridge_);
    RegisterMiscHandlers(*bridge_);
    RegisterDebugHandlers(*bridge_);
    RegisterFxHandlers(*bridge_);
    RegisterTelemetryHandlers(*bridge_);
    cosmetics_ = std::make_unique<Cosmetics>(*bridge_);
    cosmetics_->Register();
    cosmetics_->InstallHooks();

    // Pipe threads never touch game state: every line is marshalled to the game thread.
    std::weak_ptr<bool> alive = alive_;
    auto gw = gameWrapper;
    auto cv = cvarManager;
    server_ = std::make_unique<PipeServer>(
        kPipeName,
        [this, alive, gw](const std::shared_ptr<PipeConnection>& conn, std::string line) {
            gw->Execute([this, alive, conn, line = std::move(line)](GameWrapper*) {
                if (alive.lock())
                    dispatcher_.Handle(conn, line);
            });
        },
        [alive, gw, cv](const std::string& msg) {
            gw->Execute([alive, cv, msg](GameWrapper*) {
                if (alive.lock())
                    cv->log("[ReplayBridge] " + msg);
            });
        });
    bridge_->server = server_.get();
    if (server_->Start())
        bridge_->Log("listening on \\\\.\\pipe\\replaybridge");

    gameWrapper->HookEvent("Function Engine.GameViewportClient.Tick", [this](const std::string&) { OnTick(); });
    gameWrapper->HookEventWithCaller<CarWrapper>("Function TAGame.Car_TA.OnHitBall",
                                                 [this](CarWrapper car, void*, const std::string&) {
                                                     if (bridge_ && bridge_->active_scan)
                                                         bridge_->active_scan->OnCarHitBall(car);
                                                     if (bridge_)
                                                         TelemetryTouch(*bridge_, car);
                                                 });
    gameWrapper->HookEventPost("Function TAGame.GFxNameplatesManager_TA.Update", [this](const std::string&) {
        if (bridge_)
            bridge_->ApplyRenames();
    });
    // The fly camera recomputes its pose (from input, e.g. a drifting stick) after the
    // viewport tick, so a hold is re-applied once more after that.
    gameWrapper->HookEventPost("Function TAGame.CameraState_ReplayFly_TA.UpdatePOV", [this](const std::string&) {
        if (bridge_)
            bridge_->ApplyCameraHold();
    });
}

void ReplayBridgePlugin::onUnload()
{
    gameWrapper->UnhookEvent("Function Engine.GameViewportClient.Tick");
    gameWrapper->UnhookEvent("Function TAGame.Car_TA.OnHitBall");
    gameWrapper->UnhookEventPost("Function TAGame.GFxNameplatesManager_TA.Update");
    gameWrapper->UnhookEventPost("Function TAGame.CameraState_ReplayFly_TA.UpdatePOV");
    if (cosmetics_)
        cosmetics_->RemoveHooks();
    dispatcher_.CancelJobs("ReplayBridge is unloading");
    if (server_)
        server_->Stop();
    WaitForDebugScans();
    alive_.reset();
    server_.reset();
    cosmetics_.reset();
    bridge_.reset();
}

void ReplayBridgePlugin::OnTick()
{
    const auto now = std::chrono::steady_clock::now();
    float dt = last_tick_.time_since_epoch().count() == 0 ? 0.0f : std::chrono::duration<float>(now - last_tick_).count();
    last_tick_ = now;
    dt = std::min(dt, 0.5f); // a hitch (alt-tab, load) shouldn't burn job timeouts

    TrackReplayChanges(dt);
    dispatcher_.TickJobs(dt);
    if (bridge_)
        bridge_->ApplyCameraHold();
    if (cosmetics_)
        cosmetics_->Tick();
    if (bridge_)
    {
        TelemetryTick(*bridge_);
        KeepHud(*bridge_);
        KeepFx(*bridge_);
    }
}

void ReplayBridgePlugin::TrackReplayChanges(float dt)
{
    std::string id;
    if (gameWrapper->IsInReplay())
    {
        if (auto rs = gameWrapper->GetGameEventAsReplay(); !rs.IsNull())
            if (auto r = rs.GetReplay(); !r.IsNull())
                id = r.GetId().ToString();
    }
    if (id == current_replay_id_)
    {
        missing_for_ = 0;
        return;
    }
    // Seeks rebuild the replay's game event, so the id vanishes for a moment.
    // Only a sustained absence means the replay was really closed.
    if (id.empty())
    {
        missing_for_ += dt;
        if (missing_for_ < kCloseDebounceSeconds)
            return;
    }
    missing_for_ = 0;
    if (!current_replay_id_.empty())
    {
        // Leaving (or switching) replays invalidates holds, renames and scans of the old one.
        bridge_->camera_hold = {};
        bridge_->camera_track = {};
        bridge_->renames.clear();
        bridge_->original_names.clear();
        bridge_->hud_state = {};
        bridge_->fx_state = {};
        bridge_->fx_applied_to = 0;
        bridge_->telemetry_on = false;
        cosmetics_->Clear();
        if (bridge_->active_scan)
            bridge_->active_scan->Cancel("the replay was closed");
        bridge_->Emit("replay.closed", {{"id", current_replay_id_}});
    }
    current_replay_id_ = id;
    if (!id.empty())
    {
        bridge_->Remember();
        bridge_->Emit("replay.opened", {{"id", id}});
    }
}
