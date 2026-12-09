#pragma once

#include "Bridge.h"
#include "bakkesmod/core/loadout_structs.h"

// Cosmetics owns every visual override of a replay: player loadouts, paints,
// AlphaConsole-format custom decals, car/ball visibility, map and stadium
// colours. The game re-applies replicated loadouts constantly, so overrides are
// stored and re-applied from the loadout/material hooks (the approach used by
// ReplayManipulator, MIT, github.com/Martinii89/ReplayManipulatorOpenSource).
class Cosmetics
{
public:
    explicit Cosmetics(Bridge& b);

    void Register();
    void InstallHooks();
    void RemoveHooks();
    // Tick re-applies visibility flags the game resets (e.g. after a reload).
    void Tick();
    // Clear drops all overrides (replay closed).
    void Clear();

private:
    struct PlayerOverride
    {
        std::optional<pluginsdk::Loadout> loadout;
        std::string decal;
        std::optional<bool> hidden;
    };
    struct ItemInfo
    {
        int id;
        std::string name;
        int slot;
        bool paintable;
    };
    struct DecalConfig
    {
        int body_id = -1;
        int skin_id = -1;
        std::map<std::string, std::filesystem::path> body;
        std::map<std::string, std::filesystem::path> chassis;
    };
    using BallConfig = std::map<std::string, std::filesystem::path>;

    void OnLoadoutEvent(PriWrapper pri);
    void OnCarMaterials(CarWrapper car);
    void ApplyDecal(PriWrapper pri, const std::string& decal);
    void ApplyBall();

    json LoadoutJson(PriWrapper pri);
    const std::vector<ItemInfo>& Items();
    const ItemInfo* FindItem(const json& ref, int slot);
    int FindPaint(const json& ref);
    std::shared_ptr<ImageWrapper> Texture(const std::filesystem::path& p);
    void LoadDecalConfigs();

    Bridge& b_;
    std::map<std::string, PlayerOverride> overrides_; // by PriId
    bool applying_ = false;                           // re-entrancy guard for loadout hooks

    std::vector<ItemInfo> items_;
    std::unordered_map<int, size_t> item_index_;
    std::vector<std::string> paints_; // index = paint attribute id

    bool decals_loaded_ = false;
    std::map<std::string, DecalConfig> car_decals_;
    std::map<std::string, BallConfig> ball_decals_;
    std::map<std::filesystem::path, std::shared_ptr<ImageWrapper>> textures_;

    std::optional<bool> ball_hidden_;
    std::string ball_decal_;
};
