#include "pch.h"
#include "Bridge.h"
#include "PipeServer.h"

namespace
{
constexpr const char* kHudKeys[] = {"all", "replay_hud", "match_info", "player_names"};

uintptr_t HudAddress(const Bridge& b)
{
    auto pc = b.gw->GetPlayerController();
    return pc.IsNull() ? 0 : pc.GetSpectatorHud().memory_address;
}

// ApplyHud sets the viewer's HUD flags from `p` and refreshes the GFx HUD the way the game does.
json ApplyHud(Bridge& b, const json& p)
{
    auto viewer = b.Viewer();
    if (p.contains("replay_hud"))
        viewer.SetShowReplayHUD(p["replay_hud"].get<bool>() ? 1 : 0);
    if (p.contains("match_info"))
        viewer.SetShowMatchInfoHUD(p["match_info"].get<bool>() ? 1 : 0);
    if (p.contains("player_names"))
        viewer.SetShowPlayerNames(p["player_names"].get<bool>() ? 1 : 0);

    // The flags alone don't refresh the GFx HUD: apply them the way the game does,
    // and flip the engine HUD's master switch for `all`.
    json out{{"replay_hud", viewer.GetbShowReplayHUD() != 0},
             {"match_info", viewer.GetbShowMatchInfoHUD() != 0},
             {"player_names", viewer.GetbShowPlayerNames() != 0}};
    try
    {
        auto& rf = b.Reflect();
        const auto hud = HudAddress(b);
        if (!hud)
            throw std::runtime_error("no spectator HUD");
        const auto viewer_addr = *reinterpret_cast<const uintptr_t*>(&viewer);
        const auto show = rf.FindProperty(rf.ClassOf(hud), "bShowHUD");
        if (p.contains("all") && show)
            rf.Write(hud, *show, p["all"].get<bool>());
        if (const auto fn = rf.FindFunction(rf.ClassOf(viewer_addr), "EventHudVisibilityUpdated"))
            rf.Call(viewer_addr, fn, json::object());
        if (const auto fn = rf.FindFunction(rf.ClassOf(hud), "UpdateHudVisibility"))
            rf.Call(hud, fn, json::object());
        if (show)
            out["all"] = rf.Read(hud, *show);
        out["applied"] = true;
    }
    catch (const std::exception& e)
    {
        out["applied"] = false;
        out["warning"] = std::string("flags set but HUD refresh failed: ") + e.what();
    }
    return out;
}
} // namespace

void KeepHud(Bridge& b)
{
    if (b.hud_state.empty() || !b.gw->IsInReplay())
        return;
    const auto hud = HudAddress(b);
    if (!hud || hud == b.hud_applied_to)
        return;
    try
    {
        if (ApplyHud(b, b.hud_state).value("applied", false))
            b.hud_applied_to = hud;
    }
    catch (const RpcError&)
    {
        // Viewer not up yet after the reopen; try again next tick.
    }
}

void RegisterMiscHandlers(Bridge& b)
{
    b.rpc.Register("bridge.ping", "Plugin version and whether a replay is open", [&b](const json&, const Responder& r) {
        r.Ok({{"plugin", "ReplayBridge"},
              {"version", REPLAYBRIDGE_VERSION},
              {"in_replay", b.gw->IsInReplay()},
              {"clients", b.server ? b.server->ClientCount() : 0}});
    });

    b.rpc.Register("bridge.methods", "List every RPC method with a one-line summary",
                   [&b](const json&, const Responder& r) { r.Ok(b.rpc.Methods()); });

    b.rpc.Register(
        "hud.set",
        "Show/hide replay UI {all?, replay_hud?, match_info?, player_names?} (false = hidden; all=false hides everything incl. boost meter). "
        "Hidden parts stay hidden across seeks until shown again",
        [&b](const json& p, const Responder& r) {
            json want = b.hud_state.is_object() ? b.hud_state : json::object();
            for (const char* k : kHudKeys)
                if (p.contains(k))
                    want[k] = p[k].get<bool>();
            auto out = ApplyHud(b, want);
            const bool any_hidden = std::any_of(want.begin(), want.end(), [](const json& v) { return !v.get<bool>(); });
            b.hud_state = any_hidden ? want : json{};
            b.hud_applied_to = HudAddress(b);
            r.Ok(out);
        });

    b.rpc.Register("player.rename", "Change a player's displayed name {player, name}; omit name to restore",
                   [&b](const json& p, const Responder& r) {
                       auto pri = b.FindPri(Param<std::string>(p, "player"));
                       const auto id = PriId(pri);
                       const auto name = ParamOr<std::string>(p, "name", "");
                       // The game overwrites PlayerName too, so keep the original for restores.
                       b.original_names.try_emplace(id, PriName(pri));
                       const auto original = b.original_names[id];
                       if (name.empty())
                       {
                           b.renames.erase(id);
                           b.original_names.erase(id);
                       }
                       else
                       {
                           b.renames[id] = name;
                       }
                       const auto shown = name.empty() ? original : name;
                       (void)pri.ChangeNameForScoreboardAndNameplateInReplay(shown);
                       r.Ok({{"player", original}, {"display_name", shown}});
                   });

    b.rpc.Register("console.exec", "Run a BakkesMod console command {command}",
                   [&b](const json& p, const Responder& r) {
                       const auto cmd = Param<std::string>(p, "command");
                       // The debug gate and plugin loading stay with the user (F6 console),
                       // so an RPC client can't unlock memory access or load other DLLs.
                       auto first = cmd.substr(0, cmd.find_first_of(" \t;"));
                       std::ranges::transform(first, first.begin(), [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
                       if (cmd.find(';') != std::string::npos || first == "replaybridge_debug" || first == "plugin")
                           throw RpcError(rpc::kInvalidParams, "console.exec can't run '" + first + "' or chained commands; use the F6 console");
                       b.cv->executeCommand(cmd, false);
                       r.Ok({{"executed", cmd}});
                   });
}
