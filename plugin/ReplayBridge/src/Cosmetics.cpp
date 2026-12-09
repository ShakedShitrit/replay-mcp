#include "pch.h"
#include "Cosmetics.h"
#include "WaitJob.h"

#include <fstream>

#include "bakkesmod/utilities/DecalUtilities.h"
#include "bakkesmod/utilities/LoadoutUtilities.h"
#include "bakkesmod/wrappers/GameObject/MapDataWrapper.h"
#include "bakkesmod/wrappers/GameObject/MeshComponents/CarMeshComponentBaseWrapper.h"
#include "bakkesmod/wrappers/GameObject/MapListWrapper.h"
#include "bakkesmod/wrappers/items/ItemsWrapper.h"
#include "bakkesmod/wrappers/items/ProductWrapper.h"
#include "bakkesmod/wrappers/items/ProductSlotWrapper.h"
#include "bakkesmod/wrappers/items/ProductPaintWrapper.h"
#include "bakkesmod/wrappers/items/dbs/PaintDatabaseWrapper.h"
#include "bakkesmod/wrappers/SettingsWrapper.h"

using pluginsdk::Equipslot;

namespace
{
const std::vector<std::pair<std::string, Equipslot>> kSlots = {
    {"body", Equipslot::BODY},
    {"decal", Equipslot::DECAL},
    {"wheels", Equipslot::WHEELS},
    {"boost", Equipslot::ROCKETBOOST},
    {"antenna", Equipslot::ANTENNA},
    {"topper", Equipslot::TOPPER},
    {"paint_finish", Equipslot::PAINTFINISH},
    {"custom_finish", Equipslot::CUSTOMFINISH},
    {"engine_audio", Equipslot::ENGINEAUDIO},
    {"trail", Equipslot::TRAIL},
    {"goal_explosion", Equipslot::GOALEXPLOSION},
};

// ColorChanger (BakkesPlugins #150) cvars, as driven by ReplayManipulator.
constexpr const char* kCvarEnabled = "Colors_Enabled";
constexpr const char* kCvarEnabledCars = "Colors_Enabled_Cars";
const std::map<std::string, std::string> kStadiumCvars = {
    {"blue_primary", "Colors_Preference_Blue_Primary"},
    {"blue_secondary", "Colors_Preference_Blue_Secondary"},
    {"orange_primary", "Colors_Preference_Orange_Primary"},
    {"orange_secondary", "Colors_Preference_Orange_Secondary"},
};

Equipslot SlotByName(const std::string& name)
{
    for (const auto& [n, s] : kSlots)
        if (n == name)
            return s;
    std::string valid;
    for (const auto& [n, s] : kSlots)
        valid += (valid.empty() ? "" : ", ") + n;
    throw RpcError(rpc::kInvalidParams, std::format("unknown slot '{}' (valid: {})", name, valid));
}

std::string SlotName(Equipslot slot)
{
    for (const auto& [n, s] : kSlots)
        if (s == slot)
            return n;
    return std::to_string(static_cast<int>(slot));
}

std::string Lower(std::string s)
{
    std::ranges::transform(s, s.begin(), [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
    return s;
}

// ParseColor accepts "#RRGGBB" or {r,g,b} (0-255) and returns a 0-255 LinearColor.
LinearColor ParseColor255(const json& j)
{
    if (j.is_string())
    {
        auto s = j.get<std::string>();
        if (!s.empty() && s[0] == '#')
            s.erase(0, 1);
        if (s.size() != 6)
            throw RpcError(rpc::kInvalidParams, "colors must be \"#RRGGBB\" or {r,g,b}");
        const auto v = std::stoul(s, nullptr, 16);
        return {static_cast<float>((v >> 16) & 0xFF), static_cast<float>((v >> 8) & 0xFF), static_cast<float>(v & 0xFF), 255.0f};
    }
    return {j.at("r").get<float>(), j.at("g").get<float>(), j.at("b").get<float>(), 255.0f};
}

std::string Hex(const LinearColor& c, float scale)
{
    auto ch = [&](float v) { return std::clamp(static_cast<int>(std::lround(v * scale)), 0, 255); };
    return std::format("#{:02X}{:02X}{:02X}", ch(c.R), ch(c.G), ch(c.B));
}

json ColorSet(const std::vector<pluginsdk::PaintFinishColor>& set)
{
    json out = json::array();
    for (const auto& c : set)
        out.push_back({{"index", c.index}, {"row", c.position.row}, {"column", c.position.column}, {"hex", Hex(c.color, 255.0f)}});
    return out;
}

// ResolveTexture finds a pack's texture file next to its JSON or under the decal
// root. Packs are downloaded files, so the path must be relative and must stay
// inside the folder it resolves against.
std::filesystem::path ResolveTexture(const std::string& file, const std::filesystem::path& json_dir, const std::filesystem::path& root)
{
    const std::filesystem::path rel(file);
    if (rel.empty() || rel.is_absolute() || rel.has_root_name() || rel.has_root_directory())
        return {};
    std::error_code ec;
    for (const auto& base : {json_dir, root})
    {
        const auto dir = std::filesystem::weakly_canonical(base, ec);
        if (ec)
            continue;
        const auto p = std::filesystem::weakly_canonical(dir / rel, ec);
        if (ec)
            continue;
        const auto inside = p.lexically_relative(dir);
        if (inside.empty() || *inside.begin() == "..")
            continue;
        if (std::filesystem::is_regular_file(p, ec))
            return p;
    }
    return {};
}

// FindJsons lists *.json files under root (AlphaConsole texture packs).
std::vector<std::filesystem::path> FindJsons(const std::filesystem::path& root)
{
    std::vector<std::filesystem::path> out;
    std::error_code ec;
    if (!std::filesystem::exists(root, ec))
        return out;
    for (auto it = std::filesystem::recursive_directory_iterator(root, ec); it != std::filesystem::recursive_directory_iterator(); it.increment(ec))
    {
        if (ec)
            break;
        if (it->is_regular_file(ec) && it->path().extension() == ".json")
            out.push_back(it->path());
    }
    return out;
}
} // namespace

Cosmetics::Cosmetics(Bridge& b) : b_(b) {}

const std::vector<Cosmetics::ItemInfo>& Cosmetics::Items()
{
    if (!items_.empty())
        return items_;
    auto iw = b_.gw->GetItemsWrapper();
    if (iw.IsNull())
        throw RpcError(rpc::kUnavailable, "items database not available");
    for (auto prod : iw.GetAllProducts())
    {
        if (prod.IsNull())
            continue;
        auto slot = prod.GetSlot();
        ItemInfo info{prod.GetID(), prod.GetLongLabel().ToString(), slot.IsNull() ? -1 : slot.GetSlotIndex(), prod.IsPaintable()};
        if (info.name.empty())
            continue;
        item_index_[info.id] = items_.size();
        items_.push_back(std::move(info));
    }
    if (auto db = iw.GetPaintDB(); !db.IsNull())
    {
        auto paints = db.GetPaints();
        paints_.assign(paints.Count(), "");
        for (int i = 0; i < paints.Count(); ++i)
            if (auto p = paints.Get(i); !p.IsNull())
                paints_[i] = p.GetLabel();
        if (!paints_.empty())
            paints_[0] = "Unpainted";
    }
    return items_;
}

const Cosmetics::ItemInfo* Cosmetics::FindItem(const json& ref, int slot)
{
    const auto& items = Items();
    if (ref.is_number_integer())
    {
        auto it = item_index_.find(ref.get<int>());
        return it == item_index_.end() ? nullptr : &items[it->second];
    }
    const auto want = Lower(ref.get<std::string>());
    const ItemInfo* partial = nullptr;
    for (const auto& item : items)
    {
        if (item.slot != slot)
            continue;
        const auto name = Lower(item.name);
        if (name == want)
            return &item;
        if (!partial && name.find(want) != std::string::npos)
            partial = &item;
    }
    return partial;
}

int Cosmetics::FindPaint(const json& ref)
{
    Items();
    if (ref.is_null())
        return 0;
    if (ref.is_number_integer())
        return ref.get<int>();
    const auto want = Lower(ref.get<std::string>());
    for (size_t i = 0; i < paints_.size(); ++i)
        if (Lower(paints_[i]) == want)
            return static_cast<int>(i);
    std::string valid;
    for (const auto& p : paints_)
        if (!p.empty())
            valid += (valid.empty() ? "" : ", ") + p;
    throw RpcError(rpc::kInvalidParams, std::format("unknown paint '{}' (valid: {})", ref.get<std::string>(), valid));
}

json Cosmetics::LoadoutJson(PriWrapper pri)
{
    Items();
    json out{{"player", PriName(pri)}, {"team", pri.GetTeamNum2()}};
    auto loadout = LoadoutUtilities::GetLoadoutFromPri(pri, pri.GetTeamNum2());
    if (!loadout)
        return out;
    json items = json::object();
    for (const auto& [slot, data] : loadout->items)
    {
        if (std::ranges::none_of(kSlots, [slot](const auto& s) { return s.second == slot; }))
            continue; // banners, titles, avatars etc. don't show in replays
        json item{{"id", data.product_id}};
        if (auto it = item_index_.find(data.product_id); it != item_index_.end())
            item["name"] = items_[it->second].name;
        for (const auto& attr : data.attributes)
            if (attr.type == pluginsdk::ItemAttribute::AttributeType::PAINT)
                item["paint"] = attr.value >= 0 && attr.value < static_cast<int>(paints_.size()) ? json(paints_[attr.value]) : json(attr.value);
        items[SlotName(slot)] = item;
    }
    out["items"] = items;
    const auto& pf = loadout->paint_finish;
    json colors = json::object();
    if (pf.team_paint)
    {
        colors["team_color_index"] = pf.team_paint->team_color_id;
        colors["custom_color_index"] = pf.team_paint->custom_color_id;
    }
    if (pf.team_color_override)
        colors["team_color_rgb"] = Hex(*pf.team_color_override, 255.0f);
    if (pf.custom_color_override)
        colors["custom_color_rgb"] = Hex(*pf.custom_color_override, 255.0f);
    out["colors"] = colors;
    const auto id = PriId(pri);
    if (auto it = overrides_.find(id); it != overrides_.end())
    {
        out["overridden"] = true;
        if (!it->second.decal.empty())
            out["decal"] = it->second.decal;
    }
    if (auto car = pri.GetCar(); !car.IsNull())
        out["hidden"] = car.GetbHidden() != 0;
    return out;
}

void Cosmetics::LoadDecalConfigs()
{
    if (decals_loaded_)
        return;
    decals_loaded_ = true;
    const auto root = b_.gw->GetDataFolder() / "acplugin";
    const auto car_root = root / "DecalTextures";
    for (const auto& file : FindJsons(car_root))
    {
        try
        {
            std::ifstream in(file);
            const auto j = json::parse(in);
            for (const auto& [name, cfg] : j.items())
            {
                DecalConfig d;
                d.body_id = cfg.value("BodyID", -1);
                d.skin_id = cfg.value("SkinID", -1);
                for (const auto* part : {"Body", "Chassis"})
                {
                    if (!cfg.contains(part))
                        continue;
                    auto& dst = std::string(part) == "Body" ? d.body : d.chassis;
                    for (const auto& [param, tex] : cfg[part].items())
                        if (tex.is_string() && !tex.get<std::string>().empty())
                            if (auto p = ResolveTexture(tex.get<std::string>(), file.parent_path(), car_root); !p.empty())
                                dst[param] = p;
                }
                car_decals_[name] = std::move(d);
            }
        }
        catch (const std::exception& e)
        {
            b_.Log(std::format("skipping decal pack {}: {}", file.string(), e.what()));
        }
    }
    const auto ball_root = root / "BallTextures";
    for (const auto& file : FindJsons(ball_root))
    {
        try
        {
            std::ifstream in(file);
            const auto j = json::parse(in);
            for (const auto& [name, cfg] : j.items())
            {
                BallConfig ball;
                for (const auto& [param, tex] : cfg.items())
                    if (tex.is_string())
                        if (auto p = ResolveTexture(tex.get<std::string>(), file.parent_path(), ball_root); !p.empty())
                            ball[param] = p;
                ball_decals_[name] = std::move(ball);
            }
        }
        catch (const std::exception& e)
        {
            b_.Log(std::format("skipping ball pack {}: {}", file.string(), e.what()));
        }
    }
}

std::shared_ptr<ImageWrapper> Cosmetics::Texture(const std::filesystem::path& p)
{
    auto& tex = textures_[p];
    if (!tex)
        tex = std::make_shared<ImageWrapper>(p);
    return tex;
}

void Cosmetics::ApplyDecal(PriWrapper pri, const std::string& decal)
{
    auto it = car_decals_.find(decal);
    auto car = pri.GetCar();
    if (it == car_decals_.end() || car.IsNull())
        return;
    const auto ids = DecalUtilities::GetBodyAssetIds(car);
    if (!ids || ids->body_id != it->second.body_id || ids->skin_id != it->second.skin_id)
        return; // body/decal items not applied yet; the material hook will retry
    pluginsdk::BodyShaderOverride sdk;
    sdk.body_id = it->second.body_id;
    sdk.skin_id = it->second.skin_id;
    for (const auto& [param, path] : it->second.body)
        sdk.body_mic_override.textures[param] = Texture(path);
    for (const auto& [param, path] : it->second.chassis)
        sdk.chassis_mic_override.textures[param] = Texture(path);
    if (auto res = DecalUtilities::ApplyDecalToCar(car, sdk); !res)
        b_.Log("ApplyDecalToCar: " + res.error());
}

void Cosmetics::ApplyBall()
{
    if (!b_.gw->IsInReplay())
        return;
    auto rs = b_.gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return;
    auto ball = rs.GetBall();
    if (ball.IsNull())
        return;
    if (ball_hidden_ && (ball.GetbHidden() != 0) != *ball_hidden_)
        ball.SetHidden2(*ball_hidden_ ? 1 : 0);
    if (!ball_decal_.empty())
    {
        auto it = ball_decals_.find(ball_decal_);
        if (it == ball_decals_.end())
            return;
        pluginsdk::ShaderOverride sdk;
        for (const auto& [param, path] : it->second)
            sdk.textures[param] = Texture(path);
        if (auto res = DecalUtilities::ApplyDecalToBall(ball, sdk); !res)
            b_.Log("ApplyDecalToBall: " + res.error());
    }
}

void Cosmetics::OnLoadoutEvent(PriWrapper pri)
{
    if (applying_ || pri.IsNull())
        return;
    auto it = overrides_.find(PriId(pri));
    if (it == overrides_.end() || !it->second.loadout)
        return;
    auto current = LoadoutUtilities::GetLoadoutFromPri(pri, pri.GetTeamNum2());
    if (!current)
        return;
    applying_ = true;
    const auto& want = *it->second.loadout;
    if (current->items != want.items)
        LoadoutUtilities::SetLoadoutItems(pri, want.items);
    if (auto car = pri.GetCar(); !car.IsNull() && current->paint_finish != want.paint_finish)
        LoadoutUtilities::SetLoadoutPaintFinishColors(car, want.paint_finish);
    applying_ = false;
}

void Cosmetics::OnCarMaterials(CarWrapper car)
{
    if (car.IsNull())
        return;
    auto pri = car.GetPRI();
    if (pri.IsNull())
        return;
    auto it = overrides_.find(PriId(pri));
    if (it == overrides_.end())
        return;
    if (it->second.loadout && !applying_)
    {
        applying_ = true;
        LoadoutUtilities::SetLoadoutPaintFinishColors(car, it->second.loadout->paint_finish);
        applying_ = false;
    }
    if (!it->second.decal.empty())
        ApplyDecal(pri, it->second.decal);
}

void Cosmetics::Tick()
{
    if (overrides_.empty() && !ball_hidden_)
        return;
    if (!b_.gw->IsInReplay())
        return;
    auto rs = b_.gw->GetGameEventAsReplay();
    if (rs.IsNull())
        return;
    for (auto pri : rs.GetPRIs())
    {
        if (pri.IsNull())
            continue;
        auto it = overrides_.find(PriId(pri));
        if (it == overrides_.end() || !it->second.hidden)
            continue;
        if (auto car = pri.GetCar(); !car.IsNull() && (car.GetbHidden() != 0) != *it->second.hidden)
            car.SetHidden2(*it->second.hidden ? 1 : 0);
    }
    if (ball_hidden_)
        if (auto ball = rs.GetBall(); !ball.IsNull() && (ball.GetbHidden() != 0) != *ball_hidden_)
            ball.SetHidden2(*ball_hidden_ ? 1 : 0);
}

void Cosmetics::Clear()
{
    overrides_.clear();
    ball_hidden_.reset();
    ball_decal_.clear();
    b_.map_override.clear();
}

void Cosmetics::InstallHooks()
{
    auto on_pri = [this](PriWrapper pri, void*, const std::string&) { OnLoadoutEvent(pri); };
    for (const auto* fn : {"Function TAGame.PRI_TA.OnLoadoutsSetInternal", "Function TAGame.PRI_TA.OnLoadoutsSet",
                           "Function TAGame.PRI_TA.HandleLoadoutLoaded", "Function TAGame.PRI_TA.UpdateFromLoadout"})
        b_.gw->HookEventWithCaller<PriWrapper>(fn, on_pri);
    b_.gw->HookEventWithCaller<CarWrapper>("Function TAGame.Car_TA.UpdateTeamLoadout",
                                           [this](CarWrapper car, void*, const std::string&) {
                                               if (!car.IsNull())
                                                   OnLoadoutEvent(car.GetPRI());
                                           });
    b_.gw->HookEventWithCallerPost<ActorWrapper>("Function TAGame.CarMeshComponentBase_TA.InitMaterials",
                                                 [this](ActorWrapper mesh, void*, const std::string&) {
                                                     OnCarMaterials(CarMeshComponentBaseWrapper(mesh.memory_address).GetCar());
                                                 });
    b_.gw->HookEventWithCallerPost<ActorWrapper>("Function TAGame.CarMeshComponentBase_TA.SetMeshMaterialColors",
                                                 [this](ActorWrapper mesh, void*, const std::string&) {
                                                     OnCarMaterials(CarMeshComponentBaseWrapper(mesh.memory_address).GetCar());
                                                 });
    b_.gw->HookEventPost("Function TAGame.Ball_TA.EventGameEventSet", [this](const std::string&) { ApplyBall(); });
}

void Cosmetics::RemoveHooks()
{
    for (const auto* fn : {"Function TAGame.PRI_TA.OnLoadoutsSetInternal", "Function TAGame.PRI_TA.OnLoadoutsSet",
                           "Function TAGame.PRI_TA.HandleLoadoutLoaded", "Function TAGame.PRI_TA.UpdateFromLoadout",
                           "Function TAGame.Car_TA.UpdateTeamLoadout"})
        b_.gw->UnhookEvent(fn);
    b_.gw->UnhookEventPost("Function TAGame.CarMeshComponentBase_TA.InitMaterials");
    b_.gw->UnhookEventPost("Function TAGame.CarMeshComponentBase_TA.SetMeshMaterialColors");
    b_.gw->UnhookEventPost("Function TAGame.Ball_TA.EventGameEventSet");
}

void Cosmetics::Register()
{
    b_.rpc.Register("items.slots", "Loadout slot names usable in cosmetics.set", [](const json&, const Responder& r) {
        json out = json::array();
        for (const auto& [n, s] : kSlots)
            out.push_back(n);
        r.Ok(out);
    });

    b_.rpc.Register("items.search", "Search the item database {query?, slot?, limit=30}",
                    [this](const json& p, const Responder& r) {
                        const auto query = Lower(ParamOr<std::string>(p, "query", ""));
                        const int slot = p.contains("slot") ? static_cast<int>(SlotByName(p["slot"].get<std::string>())) : -1;
                        const auto limit = ParamOr<int>(p, "limit", 30);
                        json out = json::array();
                        int total = 0;
                        for (const auto& item : Items())
                        {
                            if (slot >= 0 && item.slot != slot)
                                continue;
                            if (!query.empty() && Lower(item.name).find(query) == std::string::npos)
                                continue;
                            ++total;
                            if (static_cast<int>(out.size()) < limit)
                                out.push_back({{"id", item.id}, {"name", item.name}, {"slot", SlotName(static_cast<Equipslot>(item.slot))}, {"paintable", item.paintable}});
                        }
                        r.Ok({{"total", total}, {"items", out}});
                    });

    b_.rpc.Register("items.paints", "Item paint names (for cosmetics.set paints)", [this](const json&, const Responder& r) {
        Items();
        json out = json::array();
        for (size_t i = 0; i < paints_.size(); ++i)
            if (!paints_[i].empty())
                out.push_back({{"id", i}, {"name", paints_[i]}});
        r.Ok(out);
    });

    b_.rpc.Register("items.colors", "Car colour palettes: team (blue/orange) and custom (accent) with indices",
                    [](const json&, const Responder& r) {
                        r.Ok({{"blue", ColorSet(LoadoutUtilities::GetBlueColorSet())},
                              {"orange", ColorSet(LoadoutUtilities::GetOrangeColorSet())},
                              {"custom", ColorSet(LoadoutUtilities::GetCustomColorSet())}});
                    });

    b_.rpc.Register("cosmetics.get", "Loadouts of {player} or every player: items, paints, colours, decal, hidden",
                    [this](const json& p, const Responder& r) {
                        if (p.contains("player"))
                        {
                            r.Ok(LoadoutJson(b_.FindPri(p["player"].get<std::string>())));
                            return;
                        }
                        json out = json::array();
                        for (auto pri : b_.Replay().GetPRIs())
                            if (!pri.IsNull() && !pri.GetCar().IsNull())
                                out.push_back(LoadoutJson(pri));
                        r.Ok(out);
                    });

    b_.rpc.Register(
        "cosmetics.set",
        "Override a player's look {player, items?: {slot: id|name|0}, paints?: {slot: name|id|null}, team_color_index?, "
        "custom_color_index?, team_color_rgb?, custom_color_rgb? (\"#RRGGBB\"), decal? (AlphaConsole name, \"\" clears), hidden?}",
        [this](const json& p, const Responder& r) {
            auto pri = b_.FindPri(Param<std::string>(p, "player"));
            const auto id = PriId(pri);
            auto& ovr = overrides_[id];
            pluginsdk::Loadout loadout;
            if (ovr.loadout)
                loadout = *ovr.loadout;
            else if (auto cur = LoadoutUtilities::GetLoadoutFromPri(pri, pri.GetTeamNum2()))
                loadout = *cur;

            if (p.contains("items"))
            {
                for (const auto& [slot_name, ref] : p["items"].items())
                {
                    const auto slot = SlotByName(slot_name);
                    if (ref.is_null() || (ref.is_number_integer() && ref.get<int>() == 0))
                    {
                        loadout.items.erase(slot);
                        continue;
                    }
                    const auto* item = FindItem(ref, static_cast<int>(slot));
                    if (!item)
                        throw RpcError(rpc::kInvalidParams, std::format("no {} item matching {} (use items.search)", slot_name, ref.dump()));
                    auto& data = loadout.items[slot];
                    data.slot = slot;
                    data.product_id = item->id;
                }
            }
            if (p.contains("paints"))
            {
                for (const auto& [slot_name, ref] : p["paints"].items())
                {
                    const auto slot = SlotByName(slot_name);
                    auto it = loadout.items.find(slot);
                    if (it == loadout.items.end())
                        throw RpcError(rpc::kInvalidParams, "no item equipped in slot " + slot_name);
                    auto& attrs = it->second.attributes;
                    std::erase_if(attrs, [](const auto& a) { return a.type == pluginsdk::ItemAttribute::AttributeType::PAINT; });
                    if (const int paint = FindPaint(ref); paint > 0)
                        attrs.push_back({pluginsdk::ItemAttribute::AttributeType::PAINT, paint, {0, 0, 0, 0}});
                }
            }
            auto& pf = loadout.paint_finish;
            if (p.contains("team_color_index") || p.contains("custom_color_index"))
            {
                if (!pf.team_paint)
                    pf.team_paint = pluginsdk::TeamPaint{static_cast<unsigned char>(std::min<int>(pri.GetTeamNum2(), 1))};
                if (p.contains("team_color_index"))
                    pf.team_paint->team_color_id = p["team_color_index"].get<unsigned char>();
                if (p.contains("custom_color_index"))
                    pf.team_paint->custom_color_id = p["custom_color_index"].get<unsigned char>();
            }
            if (p.contains("team_color_rgb"))
                pf.team_color_override = p["team_color_rgb"].is_null() ? std::nullopt : std::optional(ParseColor255(p["team_color_rgb"]) / 255.0f);
            if (p.contains("custom_color_rgb"))
                pf.custom_color_override = p["custom_color_rgb"].is_null() ? std::nullopt : std::optional(ParseColor255(p["custom_color_rgb"]) / 255.0f);

            if (p.contains("decal"))
            {
                const auto name = p["decal"].get<std::string>();
                if (name.empty())
                    ovr.decal.clear();
                else
                {
                    LoadDecalConfigs();
                    auto it = car_decals_.find(name);
                    if (it == car_decals_.end())
                        throw RpcError(rpc::kInvalidParams, "unknown decal '" + name + "' (see cosmetics.decals)");
                    // A custom decal replaces a specific body + decal item; equip those.
                    loadout.items[Equipslot::BODY] = {Equipslot::BODY, it->second.body_id, {}};
                    loadout.items[Equipslot::DECAL] = {Equipslot::DECAL, it->second.skin_id, {}};
                    ovr.decal = name;
                }
            }
            if (p.contains("hidden"))
                ovr.hidden = p["hidden"].get<bool>();

            ovr.loadout = loadout;
            applying_ = true;
            LoadoutUtilities::ForceSetLoadout(pri, loadout);
            applying_ = false;
            if (!ovr.decal.empty())
                ApplyDecal(pri, ovr.decal);
            if (ovr.hidden)
                if (auto car = pri.GetCar(); !car.IsNull())
                    car.SetHidden2(*ovr.hidden ? 1 : 0);
            r.Ok(LoadoutJson(pri));
        });

    b_.rpc.Register("cosmetics.reset", "Drop overrides for {player} (or everyone); the replay's own look returns after a seek",
                    [this](const json& p, const Responder& r) {
                        if (p.contains("player"))
                        {
                            auto pri = b_.FindPri(p["player"].get<std::string>());
                            overrides_.erase(PriId(pri));
                            if (auto car = pri.GetCar(); !car.IsNull())
                                car.SetHidden2(0);
                        }
                        else
                        {
                            overrides_.clear();
                        }
                        r.Ok({{"overrides", overrides_.size()}});
                    });

    b_.rpc.Register("cosmetics.decals", "Installed AlphaConsole-format custom decals (cars) and ball textures",
                    [this](const json&, const Responder& r) {
                        LoadDecalConfigs();
                        json cars = json::array(), balls = json::array();
                        for (const auto& [name, d] : car_decals_)
                            cars.push_back({{"name", name}, {"body_id", d.body_id}, {"decal_id", d.skin_id}, {"textures", d.body.size() + d.chassis.size()}});
                        for (const auto& [name, t] : ball_decals_)
                            balls.push_back({{"name", name}, {"textures", t.size()}});
                        r.Ok({{"folder", (b_.gw->GetDataFolder() / "acplugin").string()}, {"car", cars}, {"ball", balls}});
                    });

    b_.rpc.Register("ball.set", "Ball look {hidden?, decal? (ball texture name, \"\" clears)}", [this](const json& p, const Responder& r) {
        b_.Replay();
        if (p.contains("hidden"))
            ball_hidden_ = p["hidden"].get<bool>();
        if (p.contains("decal"))
        {
            ball_decal_ = p["decal"].get<std::string>();
            if (!ball_decal_.empty())
            {
                LoadDecalConfigs();
                if (!ball_decals_.contains(ball_decal_))
                    throw RpcError(rpc::kInvalidParams, "unknown ball texture '" + ball_decal_ + "' (see cosmetics.decals)");
            }
        }
        ApplyBall();
        r.Ok({{"hidden", ball_hidden_.value_or(false)}, {"decal", ball_decal_}});
    });

    b_.rpc.Register("car.rotate", "Turn a player's car in place {player, degrees}", [this](const json& p, const Responder& r) {
        auto pri = b_.FindPri(Param<std::string>(p, "player"));
        auto car = pri.GetCar();
        if (car.IsNull())
            throw RpcError(rpc::kUnavailable, "player has no car right now");
        auto rot = car.GetRotation();
        rot.Yaw += static_cast<int>(Param<float>(p, "degrees") / kRotUnitsToDeg);
        car.SetRotation(rot);
        r.Ok({{"rotation", RotToJson(car.GetRotation())}});
    });

    b_.rpc.Register("map.list", "Maps the replay can be shown on (name + display name)", [this](const json&, const Responder& r) {
        auto maps = b_.gw->GetMapListWrapper();
        if (!maps)
            throw RpcError(rpc::kUnavailable, "map list not available");
        json out = json::array();
        for (auto m : maps.GetSortedMaps())
            out.push_back({{"name", m.GetName()}, {"display", m.GetLocalizedName()}});
        r.Ok({{"current", b_.gw->GetCurrentMap()}, {"maps", out}});
    });

    b_.rpc.Register("map.change", "Show the replay on another map {map} (name from map.list, \"\" = original); reloads at the current frame",
                    [this](const json& p, const Responder& r) {
                        auto rs = b_.Replay();
                        b_.map_override = Param<std::string>(p, "map");
                        const int frame = rs.GetCurrentReplayFrame();
                        b_.Remember();
                        b_.Reopen(frame);
                        auto ready = std::make_shared<float>(-1.0f);
                        const auto id = b_.last_id;
                        b_.rpc.AddJob(std::make_unique<WaitJob>(
                            r,
                            [this, ready, id](float elapsed) -> std::optional<json> {
                                if (!b_.ReplayReady(id))
                                    return std::nullopt;
                                if (*ready < 0)
                                    *ready = elapsed;
                                if (elapsed - *ready < 0.5f)
                                    return std::nullopt;
                                b_.Viewer().SetPausedForScrub(1);
                                auto out = ReplayInfo(b_);
                                out["current_map"] = b_.gw->GetCurrentMap();
                                return out;
                            },
                            60.0f, "map change timed out"));
                    });

    b_.rpc.Register(
        "stadium.colors",
        "Stadium team colours via the ColorChanger plugin {enabled?, cars?, blue_primary?, blue_secondary?, orange_primary?, orange_secondary?} (\"#RRGGBB\")",
        [this](const json& p, const Responder& r) {
            auto cvar = [this](const std::string& name) {
                auto c = b_.cv->getCvar(name);
                if (c.IsNull())
                    throw RpcError(rpc::kUnavailable,
                                   "stadium colours need the ColorChanger BakkesMod plugin (bakkesplugins.com, plugin 150). "
                                   "Install it, then run `plugin load colorchanger` in the F6 console");
                return c;
            };
            if (p.contains("enabled"))
            {
                cvar(kCvarEnabled).setValue(p["enabled"].get<bool>());
                if (p["enabled"].get<bool>())
                {
                    // "Force default colors" in the game's settings overrides stadium colours.
                    auto settings = b_.gw->GetSettings();
                    if (settings.GetForceDefaultColors())
                        settings.SetForceDefaultColors(false);
                }
            }
            if (p.contains("cars"))
                cvar(kCvarEnabledCars).setValue(p["cars"].get<bool>());
            for (const auto& [key, name] : kStadiumCvars)
                if (p.contains(key))
                    cvar(name).setValue(ParseColor255(p[key]));
            json out{{"enabled", cvar(kCvarEnabled).getBoolValue()}, {"cars", cvar(kCvarEnabledCars).getBoolValue()}};
            for (const auto& [key, name] : kStadiumCvars)
                out[key] = Hex(cvar(name).getColorValue(), 1.0f);
            r.Ok(out);
        });
}
