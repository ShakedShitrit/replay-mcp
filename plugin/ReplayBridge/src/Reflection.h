#pragma once

// Minimal Unreal Engine 3 reflection over Rocket League's own object system,
// for game state the BakkesMod SDK does not wrap (e.g. Replay FX).
//
// Nothing is hard-coded per game build: the global name/object tables are
// located by scanning the executable for arrays whose contents look right
// ("None", "ByteProperty", ...), and internal struct offsets are calibrated
// against objects with a known layout (Core.Object.Vector = X,Y,Z at 0,4,8).
// Every memory access is SEH-guarded, so a wrong guess fails cleanly.
//
// Game thread only.

class Reflection
{
public:
    struct Layout
    {
        uintptr_t gnames = 0; // address of TArray<FNameEntry*>
        uintptr_t gobjects = 0;
        // UObject
        int outer = 0x40, name = 0x48, klass = 0x50;
        // FNameEntry name text (UTF-16)
        int name_text = 0x18;
        // UField / UStruct / UProperty (calibrated)
        int next = -1, super_field = -1, children = -1;
        int element_size = -1, prop_offset = -1, bool_mask = -1, struct_ptr = -1;
    };

    struct Property
    {
        uintptr_t object;  // the UProperty
        std::string name;
        std::string type;  // FloatProperty, IntProperty, ...
        std::string owner; // declaring class/struct
        int offset;
        int element_size;
        uint32_t bool_mask;
        uintptr_t struct_type; // for StructProperty
    };

    // Init locates tables and calibrates offsets; returns false with an error on failure.
    bool Init(std::string& error);
    [[nodiscard]] bool Ready() const { return ready_; }
    [[nodiscard]] const Layout& GetLayout() const { return l_; }

    std::string NameOf(uintptr_t obj) const;      // object's own name ("Camera_Replay_TA_0")
    std::string ClassNameOf(uintptr_t obj) const; // "Camera_Replay_TA"
    std::string PathOf(uintptr_t obj) const;      // "TAGame.PostProcessManager_TA"
    uintptr_t ClassOf(uintptr_t obj) const;

    // FindClass returns the UClass named `name` (e.g. "PostProcessManager_TA"), or 0.
    uintptr_t FindClass(const std::string& name);
    // Instances returns live (non-default, non-archetype) objects whose class is or derives from `klass`.
    std::vector<uintptr_t> Instances(uintptr_t klass, size_t limit = 64) const;
    // Properties of a class/struct, including inherited ones (base first).
    std::vector<Property> Properties(uintptr_t ustruct) const;
    std::optional<Property> FindProperty(uintptr_t ustruct, const std::string& name) const;

    // Functions declared by a class and its bases: name -> UFunction.
    std::vector<std::pair<std::string, uintptr_t>> Functions(uintptr_t klass) const;
    uintptr_t FindFunction(uintptr_t klass, const std::string& name) const;
    // Call invokes `fn` on `obj` through UObject::ProcessEvent. `args` maps parameter
    // names to values (numbers, bools, names, strings); returns every parameter's value
    // after the call (including ReturnValue and out params).
    json Call(uintptr_t obj, uintptr_t fn, const json& args);
    int process_event_index = 67;

    json Read(uintptr_t obj, const Property& p, int depth = 2) const;
    // Write supports Float/Int/Byte/Bool properties.
    void Write(uintptr_t obj, const Property& p, const json& value) const;

private:
    std::string NameByIndex(int index) const;
public:
    // IndexOfName maps a name string to its FName index (-1 if absent); builds a cache on first use.
    int IndexOfName(const std::string& name);

private:
    int NameCount() const;
    int ObjectCount() const;
    uintptr_t ObjectAt(int i) const;
    bool IsA(uintptr_t klass, uintptr_t base) const;
    uintptr_t FindObjectByPath(const std::string& class_name, const std::string& name, const std::string& outer);
    bool Calibrate(std::string& error);
    json ReadStruct(uintptr_t addr, uintptr_t ustruct, int depth) const;

    Layout l_;
    bool ready_ = false;
    std::unordered_map<std::string, uintptr_t> class_cache_;
    std::unordered_map<std::string, int> name_index_;
};

// Guarded memory access helpers (false/0 on access violation).
bool MemRead(uintptr_t addr, void* out, size_t n);
bool MemWrite(uintptr_t addr, const void* in, size_t n);
template <typename T>
T MemGet(uintptr_t addr, T fallback = T{})
{
    T v{};
    return MemRead(addr, &v, sizeof(T)) ? v : fallback;
}
