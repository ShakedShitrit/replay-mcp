#include "pch.h"
#include "Bridge.h"

// Replay FX (the in-replay "F" panel). The panel's controls are user settings
// (GFxData_UserSetting_TA in GFxData_Settings_TA.UserSettings, group "ReplayFX").
// Setting them through the setting's own SetScalarValue/SetListValue does
// exactly what moving the slider does: stores the value, runs the game's change
// handler (which applies the effect) and refreshes the panel. Note they are
// user preferences, so they persist until changed back (fx.reset).

namespace
{
struct FxControl
{
    const char* key; // tool-facing name
    const char* id;  // user setting Id
    const char* help;
};

const FxControl kControls[] = {
    {"focus_distance", "CameraDOF", "depth-of-field focus distance, 0-1"},
    // Matched against the F-menu sliders: Focus Blur drives the kernel size.
    {"focus_blur", "CameraDOFKernel", "depth-of-field blur (kernel size), 2-32"},
    {"focus_strength", "CameraDOFMaxFar", "depth-of-field strength, 0-1"},
    {"green_screen", "CameraGreenScreen", "None, Red, Green, Blue, Black, White"},
    {"filter", "ImageColorFilter", "image filter name"},
    {"filter_intensity", "CameraImageFilterIntensity", "image filter intensity, 0-1"},
    {"vignette", "CameraImageOverlayIntensity", "vignette (image overlay) intensity, 0-1"},
};

struct Setting
{
    uintptr_t object;
    std::string id;
    int type; // 0 list, 1 bool, 2 scalar
    std::string value;
    std::string default_value;
    std::vector<std::string> values;
    std::vector<std::string> labels;
    float min = 0, max = 1, step = 0;
};

std::vector<std::string> Split(const std::string& s)
{
    std::vector<std::string> out;
    size_t start = 0;
    while (start <= s.size() && !s.empty())
    {
        const auto comma = s.find(',', start);
        out.push_back(s.substr(start, comma == std::string::npos ? std::string::npos : comma - start));
        if (comma == std::string::npos)
            break;
        start = comma + 1;
    }
    return out;
}

std::string Norm(std::string s)
{
    std::erase_if(s, [](char c) { return c == ' ' || c == '_' || c == '-'; });
    std::ranges::transform(s, s.begin(), [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
    return s;
}

// LoadSettings reads every ReplayFX user setting from the live settings object.
std::map<std::string, Setting> LoadSettings(Bridge& b)
{
    auto& rf = b.Reflect();
    const auto settings_class = rf.FindClass("GFxData_Settings_TA");
    const auto user_setting_class = rf.FindClass("GFxData_UserSetting_TA");
    if (!settings_class || !user_setting_class)
        throw RpcError(rpc::kUnavailable, "settings classes not found");
    const auto instances = rf.Instances(settings_class, 4);
    if (instances.empty())
        throw RpcError(rpc::kUnavailable, "settings object not found");
    const auto list_prop = rf.FindProperty(settings_class, "UserSettings");
    if (!list_prop)
        throw RpcError(rpc::kUnavailable, "UserSettings not found");

    auto prop = [&](const char* name) {
        auto p = rf.FindProperty(user_setting_class, name);
        if (!p)
            throw RpcError(rpc::kUnavailable, std::string("user setting field missing: ") + name);
        return *p;
    };
    const auto p_id = prop("Id"), p_group = prop("Group"), p_type = prop("Type"), p_value = prop("Value"),
               p_default = prop("DefaultValue"), p_values = prop("Values"), p_labels = prop("Labels"), p_limits = prop("Limits");

    std::map<std::string, Setting> out;
    const auto array = instances.front() + list_prop->offset;
    const auto data = MemGet<uintptr_t>(array);
    const int count = MemGet<int>(array + 8);
    for (int i = 0; i < count && i < 4096; ++i)
    {
        const auto s = MemGet<uintptr_t>(data + static_cast<uintptr_t>(i) * 8);
        if (!s || rf.Read(s, p_group).get<std::string>() != "ReplayFX")
            continue;
        Setting st{s, rf.Read(s, p_id).get<std::string>(), rf.Read(s, p_type).get<int>(), rf.Read(s, p_value).get<std::string>(),
                   rf.Read(s, p_default).get<std::string>()};
        if (st.type == 0)
        {
            st.values = Split(rf.Read(s, p_values).get<std::string>());
            st.labels = Split(rf.Read(s, p_labels).get<std::string>());
        }
        else
        {
            const auto limits = rf.Read(s, p_limits, 1);
            st.min = limits.value("Min", 0.0f);
            st.max = limits.value("Max", 1.0f);
            st.step = limits.value("interval", 0.0f);
        }
        out[st.id] = std::move(st);
    }
    if (out.empty())
        throw RpcError(rpc::kUnavailable, "no ReplayFX settings found (open a replay first)");
    return out;
}

json Describe(const std::map<std::string, Setting>& settings)
{
    json out = json::object();
    for (const auto& c : kControls)
    {
        auto it = settings.find(c.id);
        if (it == settings.end())
            continue;
        const auto& s = it->second;
        json j{{"setting", s.id}, {"help", c.help}, {"default", s.default_value}};
        if (s.type == 0)
        {
            j["value"] = s.value;
            j["options"] = s.values;
        }
        else
        {
            j["value"] = std::stof(s.value.empty() ? "0" : s.value);
            j["min"] = s.min;
            j["max"] = s.max;
            j["step"] = s.step;
        }
        out[c.key] = j;
    }
    return out;
}

// OpenFxMenu opens the replay's Special FX panel. Choosing a green-screen colour or a filter
// faults while the panel is closed (the panel owns the UI those controls update), and a
// reload closes it.
bool OpenFxMenu(Bridge& b)
{
    auto& rf = b.Reflect();
    const auto hud = HudAddress(b);
    if (!hud)
        return false;
    const auto fn = rf.FindFunction(rf.ClassOf(hud), "OpenReplayFXMenu");
    if (!fn)
        return false;
    try
    {
        b.Trail("OpenReplayFXMenu");
        rf.Call(hud, fn, json::object());
        return true;
    }
    catch (const std::runtime_error&)
    {
        return false;
    }
}

// Apply sets one control. `validate` is off for resets: some game defaults sit
// outside the panel's slider range (focus strength defaults to 0, i.e. off).
void Apply(Bridge& b, const Setting& s, const json& value, bool validate = true)
{
    auto& rf = b.Reflect();
    const auto fn_name = s.type == 0 ? "SetListValue" : "SetScalarValue";
    const auto fn = rf.FindFunction(rf.ClassOf(s.object), fn_name);
    if (!fn)
        throw RpcError(rpc::kUnavailable, std::string("setter missing: ") + fn_name);
    if (s.type == 0)
    {
        const auto want = Norm(value.get<std::string>());
        std::string chosen;
        for (size_t i = 0; i < s.values.size(); ++i)
            if (Norm(s.values[i]) == want || (i < s.labels.size() && Norm(s.labels[i]) == want))
                chosen = s.values[i];
        if (chosen.empty())
        {
            std::string opts;
            for (const auto& v : s.values)
                opts += (opts.empty() ? "" : ", ") + v;
            throw RpcError(rpc::kInvalidParams, std::format("{}: unknown option '{}' (options: {})", s.id, value.get<std::string>(), opts));
        }
        try
        {
            rf.Call(s.object, fn, {{"InValue", chosen}, {"bVisualOnly", false}});
        }
        catch (const std::runtime_error&)
        {
            // Panel closed: open it, look the setting up again (opening can rebuild the
            // settings objects) and retry once.
            if (!OpenFxMenu(b))
                throw;
            const auto fresh = LoadSettings(b);
            const auto it = fresh.find(s.id);
            if (it == fresh.end())
                throw;
            rf.Call(it->second.object, fn, {{"InValue", chosen}, {"bVisualOnly", false}});
        }
        return;
    }
    float v = value.get<float>();
    if (validate && (v < s.min || v > s.max))
        throw RpcError(rpc::kInvalidParams, std::format("{}: {} is outside {}..{}", s.id, v, s.min, s.max));
    if (validate && s.step > 0)
        v = s.min + std::round((v - s.min) / s.step) * s.step;
    rf.Call(s.object, fn, {{"InValue", std::format("{:.4f}", v)}, {"FloatValue", v}, {"bVisualOnly", false}});
}
} // namespace

void KeepFx(Bridge& b)
{
    // Experimental and off by default (BUG-0001 H1): the replay server re-applies FX itself after a reload
    // has finished. Set `replaybridge_fx_keep 1` in the F6 console to bring the automatic version back.
    if (auto c = b.cv->getCvar("replaybridge_fx_keep"); !c || !c.getBoolValue())
        return;
    if (!b.fx_state.is_object() || b.fx_state.empty() || !b.gw->IsInReplay())
        return;
    const auto hud = HudAddress(b);
    if (!hud || hud == b.fx_applied_to)
        return;
    // A reopen builds a new HUD, and the game resets its FX around then. Wait a moment for
    // the settings to exist, and don't retry every tick if the game isn't ready.
    if (b.fx_retry_wait > 0)
    {
        --b.fx_retry_wait;
        return;
    }
    try
    {
        b.Trail("KeepFx apply");
        auto settings = LoadSettings(b);
        for (const auto& c : kControls)
        {
            if (!b.fx_state.contains(c.key))
                continue;
            auto it = settings.find(c.id);
            if (it != settings.end())
                Apply(b, it->second, b.fx_state[c.key]);
        }
        b.fx_applied_to = hud;
    }
    catch (const std::exception&)
    {
        // Try again in a few frames, but give up after a while rather than fault forever.
        if (++b.fx_attempts >= 20)
            b.fx_applied_to = hud;
        b.fx_retry_wait = 15;
        return;
    }
    b.fx_attempts = 0;
}

void RegisterFxHandlers(Bridge& b)
{
    b.cv->registerCvar("replaybridge_fx_keep", "0", "Re-apply Replay FX automatically after a replay reload (experimental)", false, true, 0, true, 1, false);
    b.rpc.Register("fx.get", "Replay FX state: focus_distance, focus_blur, focus_strength, green_screen, filter, filter_intensity, vignette",
                   [&b](const json&, const Responder& r) { r.Ok(Describe(LoadSettings(b))); });

    b.rpc.Register("fx.set", "Set Replay FX {focus_distance?, focus_blur?, focus_strength?, green_screen?, filter?, filter_intensity?, vignette?}",
                   [&b](const json& p, const Responder& r) {
                       auto settings = LoadSettings(b);
                       for (const auto& [key, value] : p.items())
                       {
                           const auto* c = std::ranges::find_if(kControls, [&](const FxControl& c) { return key == c.key; });
                           if (c == std::end(kControls))
                               throw RpcError(rpc::kInvalidParams, "unknown fx control " + key);
                           auto it = settings.find(c->id);
                           if (it == settings.end())
                               throw RpcError(rpc::kUnavailable, std::string("setting not present: ") + c->id);
                           try
                           {
                               Apply(b, it->second, value);
                           }
                           catch (const std::runtime_error& e)
                           {
                               throw RpcError(rpc::kInternal, std::string(c->key) + ": " + e.what());
                           }
                           // Remembered so a reopen (seek, map change) can restore it; see KeepFx.
                           if (!b.fx_state.is_object())
                               b.fx_state = json::object();
                           b.fx_state[c->key] = value;
                       }
                       b.fx_applied_to = HudAddress(b);
                       r.Ok(Describe(LoadSettings(b)));
                   });

    b.rpc.Register("fx.reset", "Restore every Replay FX control to its default", [&b](const json&, const Responder& r) {
        auto settings = LoadSettings(b);
        for (const auto& [id, s] : settings)
            Apply(b, s, s.type == 0 ? json(s.default_value) : json(std::stof(s.default_value.empty() ? "0" : s.default_value)), false);
        b.fx_state = {};
        r.Ok(Describe(LoadSettings(b)));
    });
}
