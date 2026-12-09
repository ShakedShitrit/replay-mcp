#pragma once

#include "Bridge.h"
#include "Cosmetics.h"
#include "Dispatcher.h"
#include "PipeServer.h"

// ReplayBridgePlugin exposes replay control to replay-mcp over a named pipe.
class ReplayBridgePlugin final : public BakkesMod::Plugin::BakkesModPlugin
{
public:
    void onLoad() override;
    void onUnload() override;

private:
    void OnTick();
    void TrackReplayChanges(float dt);

    Dispatcher dispatcher_;
    std::unique_ptr<Bridge> bridge_;
    std::unique_ptr<Cosmetics> cosmetics_;
    std::unique_ptr<PipeServer> server_;
    // alive_ lets queued game-thread callbacks detect that the plugin unloaded.
    std::shared_ptr<bool> alive_;
    std::chrono::steady_clock::time_point last_tick_{};
    std::string current_replay_id_;
    float missing_for_ = 0;
};
