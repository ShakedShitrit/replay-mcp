#include "pch.h"
#include "Reflection.h"

#include <psapi.h>
#pragma comment(lib, "psapi.lib")

// MemRead/MemWrite must not hold C++ objects with destructors (SEH frames).
bool MemRead(uintptr_t addr, void* out, size_t n)
{
    if (addr < 0x10000)
        return false;
    __try
    {
        memcpy(out, reinterpret_cast<const void*>(addr), n);
        return true;
    }
    __except (EXCEPTION_EXECUTE_HANDLER)
    {
        return false;
    }
}

bool MemWrite(uintptr_t addr, const void* in, size_t n)
{
    if (addr < 0x10000)
        return false;
    __try
    {
        memcpy(reinterpret_cast<void*>(addr), in, n);
        return true;
    }
    __except (EXCEPTION_EXECUTE_HANDLER)
    {
        return false;
    }
}

namespace
{
constexpr int kMaxNameChars = 256;

bool LooksLikePointer(uintptr_t p)
{
    return p > 0x10000 && p < 0x7FFFFFFFFFFF && (p & 0x3) == 0;
}

std::string ReadWide(uintptr_t addr, int max_chars)
{
    wchar_t buf[kMaxNameChars + 1]{};
    max_chars = std::min(max_chars, kMaxNameChars);
    if (!MemRead(addr, buf, max_chars * sizeof(wchar_t)))
        return {};
    std::string out;
    for (int i = 0; i < max_chars && buf[i]; ++i)
        out.push_back(buf[i] < 128 ? static_cast<char>(buf[i]) : '?');
    return out;
}

std::string Hex(uintptr_t a)
{
    return std::format("0x{:X}", a);
}
} // namespace

int Reflection::NameCount() const
{
    return MemGet<int>(l_.gnames + 8);
}

int Reflection::ObjectCount() const
{
    return MemGet<int>(l_.gobjects + 8);
}

uintptr_t Reflection::ObjectAt(int i) const
{
    const auto data = MemGet<uintptr_t>(l_.gobjects);
    return data ? MemGet<uintptr_t>(data + static_cast<uintptr_t>(i) * 8) : 0;
}

std::string Reflection::NameByIndex(int index) const
{
    if (index < 0 || index >= NameCount())
        return {};
    const auto data = MemGet<uintptr_t>(l_.gnames);
    const auto entry = MemGet<uintptr_t>(data + static_cast<uintptr_t>(index) * 8);
    return entry ? ReadWide(entry + l_.name_text, kMaxNameChars) : std::string{};
}

std::string Reflection::NameOf(uintptr_t obj) const
{
    if (!obj)
        return {};
    const int index = MemGet<int>(obj + l_.name, -1);
    const int number = MemGet<int>(obj + l_.name + 4, 0);
    auto n = NameByIndex(index);
    if (number > 0)
        n += std::format("_{}", number - 1);
    return n;
}

uintptr_t Reflection::ClassOf(uintptr_t obj) const
{
    return obj ? MemGet<uintptr_t>(obj + l_.klass) : 0;
}

std::string Reflection::ClassNameOf(uintptr_t obj) const
{
    const auto c = ClassOf(obj);
    return c ? NameByIndex(MemGet<int>(c + l_.name, -1)) : std::string{};
}

std::string Reflection::PathOf(uintptr_t obj) const
{
    std::string path = NameOf(obj);
    auto outer = MemGet<uintptr_t>(obj + l_.outer);
    for (int i = 0; i < 6 && outer; ++i)
    {
        path = NameOf(outer) + "." + path;
        outer = MemGet<uintptr_t>(outer + l_.outer);
    }
    return path;
}

bool Reflection::Init(std::string& error)
{
    ready_ = false;
    class_cache_.clear();
    name_index_.clear();
    MODULEINFO mi{};
    if (!GetModuleInformation(GetCurrentProcess(), GetModuleHandleW(nullptr), &mi, sizeof(mi)))
    {
        error = "cannot query the game module";
        return false;
    }
    const auto base = reinterpret_cast<uintptr_t>(mi.lpBaseOfDll);
    const auto end = base + mi.SizeOfImage;

    // Candidate TArrays {data, count, max} in the executable's writable data.
    struct Candidate
    {
        uintptr_t at;
        int count;
    };
    std::vector<Candidate> arrays;
    MEMORY_BASIC_INFORMATION mbi{};
    for (uintptr_t a = base; a < end && VirtualQuery(reinterpret_cast<void*>(a), &mbi, sizeof(mbi)); a += mbi.RegionSize)
    {
        if (mbi.State != MEM_COMMIT || !(mbi.Protect & (PAGE_READWRITE | PAGE_WRITECOPY | PAGE_EXECUTE_READWRITE)))
            continue;
        std::vector<uint8_t> buf(mbi.RegionSize);
        if (!MemRead(a, buf.data(), buf.size()))
            continue;
        for (size_t off = 0; off + 16 <= buf.size(); off += 8)
        {
            uintptr_t data;
            int count, max;
            memcpy(&data, &buf[off], 8);
            memcpy(&count, &buf[off + 8], 4);
            memcpy(&max, &buf[off + 12], 4);
            if (LooksLikePointer(data) && count >= 10000 && count <= max && max <= 20000000)
                arrays.push_back({a + off, count});
        }
    }

    // GNames: entries 0 and 1 are "None" and "ByteProperty".
    for (const auto& c : arrays)
    {
        l_.gnames = c.at;
        if (NameByIndex(0) == "None" && NameByIndex(1) == "ByteProperty")
            break;
        l_.gnames = 0;
    }
    if (!l_.gnames)
    {
        error = "name table not found";
        return false;
    }

    // GObjects: the largest other array whose entries are objects with resolvable names and classes.
    int best = 0;
    for (const auto& c : arrays)
    {
        if (c.at == l_.gnames || c.count <= best)
            continue;
        l_.gobjects = c.at;
        int good = 0;
        for (int i = 0; i < 64; ++i)
        {
            const auto o = ObjectAt(i);
            if (o && !NameOf(o).empty() && !ClassNameOf(o).empty())
                ++good;
        }
        if (good >= 56)
            best = c.count;
        else
            l_.gobjects = 0;
        if (best)
            break;
    }
    if (!l_.gobjects)
    {
        error = "object table not found";
        return false;
    }
    if (!Calibrate(error))
        return false;
    ready_ = true;
    return true;
}

int Reflection::IndexOfName(const std::string& name)
{
    if (name_index_.empty())
    {
        const int n = NameCount();
        name_index_.reserve(n);
        for (int i = 0; i < n; ++i)
            if (auto s = NameByIndex(i); !s.empty())
                name_index_.emplace(std::move(s), i);
    }
    const auto it = name_index_.find(name);
    return it == name_index_.end() ? -1 : it->second;
}

uintptr_t Reflection::FindObjectByPath(const std::string& class_name, const std::string& name, const std::string& outer)
{
    const int name_idx = IndexOfName(name);
    const int class_idx = IndexOfName(class_name);
    if (name_idx < 0 || class_idx < 0)
        return 0;
    const int n = ObjectCount();
    for (int i = 0; i < n; ++i)
    {
        const auto o = ObjectAt(i);
        if (!o || MemGet<int>(o + l_.name, -1) != name_idx)
            continue;
        if (MemGet<int>(ClassOf(o) + l_.name, -1) != class_idx)
            continue;
        if (!outer.empty() && NameOf(MemGet<uintptr_t>(o + l_.outer)) != outer)
            continue;
        return o;
    }
    return 0;
}

bool Reflection::Calibrate(std::string& error)
{
    // UStruct::Children and UField::Next from Core.Object.Vector {X, Y, Z}.
    const auto vec = FindObjectByPath("ScriptStruct", "Vector", "Object");
    if (!vec)
    {
        error = "calibration: Core.Object.Vector not found";
        return false;
    }
    for (int off = 0x58; off < 0x140 && l_.children < 0; off += 8)
    {
        const auto p = MemGet<uintptr_t>(vec + off);
        if (LooksLikePointer(p) && NameOf(p) == "X" && ClassNameOf(p) == "FloatProperty")
            l_.children = off;
    }
    if (l_.children < 0)
    {
        error = "calibration: UStruct::Children not found";
        return false;
    }
    const auto x = MemGet<uintptr_t>(vec + l_.children);
    for (int off = 0x58; off < 0x100 && l_.next < 0; off += 8)
    {
        const auto p = MemGet<uintptr_t>(x + off);
        if (LooksLikePointer(p) && NameOf(p) == "Y")
            l_.next = off;
    }
    if (l_.next < 0)
    {
        error = "calibration: UField::Next not found";
        return false;
    }
    const auto y = MemGet<uintptr_t>(x + l_.next);
    const auto z = MemGet<uintptr_t>(y + l_.next);
    for (int off = 0x60; off < 0x140 && l_.prop_offset < 0; off += 4)
        if (MemGet<int>(x + off, -1) == 0 && MemGet<int>(y + off, -1) == 4 && MemGet<int>(z + off, -1) == 8)
            l_.prop_offset = off;
    if (l_.prop_offset < 0)
    {
        error = "calibration: UProperty::Offset not found";
        return false;
    }
    for (int off = 0x60; off < l_.prop_offset && l_.element_size < 0; off += 4)
        if (MemGet<int>(x + off) == 4 && MemGet<int>(y + off) == 4 && MemGet<int>(z + off) == 4 && MemGet<int>(x + off - 4) == 1)
            l_.element_size = off;

    // UStruct::SuperField from Engine.Actor -> Core.Object.
    const auto actor = FindClass("Actor");
    const auto object = FindClass("Object");
    if (!actor || !object)
    {
        error = "calibration: Actor/Object classes not found";
        return false;
    }
    for (int off = 0x58; off < 0x140 && l_.super_field < 0; off += 8)
        if (off != l_.children && MemGet<uintptr_t>(actor + off) == object)
            l_.super_field = off;
    if (l_.super_field < 0)
    {
        error = "calibration: UStruct::SuperField not found";
        return false;
    }

    // UBoolProperty::BitMask and UStructProperty::Struct from Actor's own properties.
    std::vector<uintptr_t> bools;
    uintptr_t location = 0;
    for (auto f = MemGet<uintptr_t>(actor + l_.children); f && bools.size() < 64; f = MemGet<uintptr_t>(f + l_.next))
    {
        const auto cls = ClassNameOf(f);
        if (cls == "BoolProperty")
            bools.push_back(f);
        else if (cls == "StructProperty" && NameOf(f) == "Location")
            location = f;
    }
    for (int off = l_.prop_offset + 4; off < l_.prop_offset + 0x60 && l_.bool_mask < 0 && bools.size() >= 4; off += 4)
    {
        std::set<uint32_t> seen;
        bool ok = true;
        for (auto b : bools)
        {
            const auto m = MemGet<uint32_t>(b + off);
            ok = ok && m && (m & (m - 1)) == 0;
            seen.insert(m);
        }
        if (ok && seen.size() >= 3)
            l_.bool_mask = off;
    }
    if (location)
        for (int off = (l_.prop_offset + 4 + 7) & ~7; off < l_.prop_offset + 0x60 && l_.struct_ptr < 0; off += 8)
            if (MemGet<uintptr_t>(location + off) == vec)
                l_.struct_ptr = off;
    if (l_.bool_mask < 0 || l_.struct_ptr < 0)
    {
        error = std::format("calibration: bool mask ({}) / struct pointer ({}) not found", l_.bool_mask, l_.struct_ptr);
        return false;
    }
    return true;
}

uintptr_t Reflection::FindClass(const std::string& name)
{
    if (auto it = class_cache_.find(name); it != class_cache_.end())
        return it->second;
    const auto c = FindObjectByPath("Class", name, "");
    if (c)
        class_cache_[name] = c;
    return c;
}

bool Reflection::IsA(uintptr_t klass, uintptr_t base) const
{
    for (int i = 0; i < 64 && klass; ++i, klass = MemGet<uintptr_t>(klass + l_.super_field))
        if (klass == base)
            return true;
    return false;
}

std::vector<uintptr_t> Reflection::Instances(uintptr_t klass, size_t limit) const
{
    std::vector<uintptr_t> out;
    const int n = ObjectCount();
    for (int i = 0; i < n && out.size() < limit; ++i)
    {
        const auto o = ObjectAt(i);
        if (!o || !IsA(ClassOf(o), klass))
            continue;
        if (NameOf(o).starts_with("Default__"))
            continue;
        out.push_back(o);
    }
    return out;
}

std::vector<Reflection::Property> Reflection::Properties(uintptr_t ustruct) const
{
    std::vector<uintptr_t> chain;
    for (auto s = ustruct; s && chain.size() < 64; s = MemGet<uintptr_t>(s + l_.super_field))
        chain.push_back(s);
    std::vector<Property> out;
    for (auto it = chain.rbegin(); it != chain.rend(); ++it)
    {
        const auto owner = NameOf(*it);
        int guard = 0;
        for (auto f = MemGet<uintptr_t>(*it + l_.children); f && guard < 4096; f = MemGet<uintptr_t>(f + l_.next), ++guard)
        {
            const auto type = ClassNameOf(f);
            if (!type.ends_with("Property"))
                continue;
            Property p{f, NameOf(f), type, owner, MemGet<int>(f + l_.prop_offset), MemGet<int>(f + l_.element_size), 0, 0};
            if (type == "BoolProperty")
                p.bool_mask = MemGet<uint32_t>(f + l_.bool_mask);
            if (type == "StructProperty")
                p.struct_type = MemGet<uintptr_t>(f + l_.struct_ptr);
            out.push_back(std::move(p));
        }
    }
    return out;
}

std::optional<Reflection::Property> Reflection::FindProperty(uintptr_t ustruct, const std::string& name) const
{
    for (auto& p : Properties(ustruct))
        if (_stricmp(p.name.c_str(), name.c_str()) == 0)
            return p;
    return std::nullopt;
}

std::vector<std::pair<std::string, uintptr_t>> Reflection::Functions(uintptr_t klass) const
{
    std::vector<std::pair<std::string, uintptr_t>> out;
    for (auto s = klass; s; s = MemGet<uintptr_t>(s + l_.super_field))
    {
        int guard = 0;
        for (auto f = MemGet<uintptr_t>(s + l_.children); f && guard < 8192; f = MemGet<uintptr_t>(f + l_.next), ++guard)
            if (ClassNameOf(f) == "Function")
                out.emplace_back(NameOf(f), f);
    }
    return out;
}

uintptr_t Reflection::FindFunction(uintptr_t klass, const std::string& name) const
{
    for (const auto& [n, f] : Functions(klass))
        if (_stricmp(n.c_str(), name.c_str()) == 0)
            return f;
    return 0;
}

namespace
{
using ProcessEventFn = void(__fastcall*)(uintptr_t self, uintptr_t fn, void* parms, void* result);

// InvokeProcessEvent isolates the raw call so SEH can report a fault instead of
// taking the game down silently (the game state may still be inconsistent).
bool InvokeProcessEvent(ProcessEventFn pe, uintptr_t obj, uintptr_t fn, void* parms)
{
    __try
    {
        pe(obj, fn, parms, nullptr);
        return true;
    }
    __except (EXCEPTION_EXECUTE_HANDLER)
    {
        return false;
    }
}
} // namespace

json Reflection::Call(uintptr_t obj, uintptr_t fn, const json& args)
{
    const auto params = Properties(fn);
    size_t size = 0;
    for (const auto& p : params)
        size = std::max<size_t>(size, static_cast<size_t>(p.offset) + std::max(p.element_size, 0));
    if (size > 4096)
        throw std::runtime_error("function frame too large");
    std::vector<uint8_t> frame(std::max<size_t>(size, 16) + 64, 0);
    std::vector<std::wstring> strings; // keep FString buffers alive across the call
    strings.reserve(args.size());

    for (const auto& [name, value] : args.items())
    {
        auto it = std::ranges::find_if(params, [&](const Property& p) { return _stricmp(p.name.c_str(), name.c_str()) == 0; });
        if (it == params.end())
            throw std::runtime_error("no parameter " + name);
        uint8_t* at = frame.data() + it->offset;
        const auto& t = it->type;
        if (t == "FloatProperty")
        {
            const float v = value.get<float>();
            memcpy(at, &v, 4);
        }
        else if (t == "IntProperty")
        {
            const int v = value.get<int>();
            memcpy(at, &v, 4);
        }
        else if (t == "ByteProperty")
            *at = static_cast<uint8_t>(value.get<int>());
        else if (t == "BoolProperty")
        {
            uint32_t bits;
            memcpy(&bits, at, 4);
            bits = value.get<bool>() ? (bits | it->bool_mask) : (bits & ~it->bool_mask);
            memcpy(at, &bits, 4);
        }
        else if (t == "NameProperty")
        {
            const int idx = IndexOfName(value.get<std::string>());
            if (idx < 0)
                throw std::runtime_error("unknown name " + value.get<std::string>());
            const int64_t fname = idx; // index + instance number 0
            memcpy(at, &fname, 8);
        }
        else if (t == "StrProperty")
        {
            const auto s = value.get<std::string>();
            strings.emplace_back(s.begin(), s.end());
            const auto* data = strings.back().c_str();
            const int count = static_cast<int>(strings.back().size()) + 1;
            memcpy(at, &data, 8);
            memcpy(at + 8, &count, 4);
            memcpy(at + 12, &count, 4);
        }
        else if (t == "ObjectProperty")
        {
            const uintptr_t v = value.is_string() ? std::stoull(value.get<std::string>(), nullptr, 16) : value.get<uintptr_t>();
            memcpy(at, &v, 8);
        }
        else
            throw std::runtime_error("unsupported parameter type " + t);
    }

    const auto vtable = MemGet<uintptr_t>(obj);
    const auto pe = MemGet<uintptr_t>(vtable + static_cast<uintptr_t>(process_event_index) * 8);
    if (!vtable || !pe)
        throw std::runtime_error("object has no vtable");
    if (!InvokeProcessEvent(reinterpret_cast<ProcessEventFn>(pe), obj, fn, frame.data()))
        throw std::runtime_error("ProcessEvent faulted");

    json out = json::object();
    const auto base = reinterpret_cast<uintptr_t>(frame.data());
    for (const auto& p : params)
        if (p.type != "StrProperty" || !args.contains(p.name)) // our own string buffers are not engine-owned
            out[p.name] = Read(base, p, 1);
    return out;
}

json Reflection::ReadStruct(uintptr_t addr, uintptr_t ustruct, int depth) const
{
    json out = json::object();
    for (const auto& p : Properties(ustruct))
        out[p.name] = Read(addr, p, depth);
    return out;
}

json Reflection::Read(uintptr_t obj, const Property& p, int depth) const
{
    const uintptr_t at = obj + p.offset;
    const auto& t = p.type;
    if (t == "FloatProperty")
        return MemGet<float>(at);
    if (t == "IntProperty")
        return MemGet<int>(at);
    if (t == "ByteProperty")
        return MemGet<uint8_t>(at);
    if (t == "BoolProperty")
        return (MemGet<uint32_t>(at) & p.bool_mask) != 0;
    if (t == "NameProperty")
        return NameByIndex(MemGet<int>(at, -1));
    if (t == "StrProperty")
    {
        const auto data = MemGet<uintptr_t>(at);
        const int count = MemGet<int>(at + 8);
        return data && count > 0 ? ReadWide(data, std::min(count, kMaxNameChars)) : std::string{};
    }
    if (t == "ObjectProperty" || t == "ClassProperty" || t == "ComponentProperty")
    {
        const auto o = MemGet<uintptr_t>(at);
        if (!o)
            return nullptr;
        return {{"address", Hex(o)}, {"name", NameOf(o)}, {"class", ClassNameOf(o)}};
    }
    if (t == "StructProperty")
    {
        if (depth <= 0 || !p.struct_type)
            return std::format("<{}>", NameOf(p.struct_type));
        return ReadStruct(at, p.struct_type, depth - 1);
    }
    if (t == "ArrayProperty")
        return {{"count", MemGet<int>(at + 8)}, {"data", Hex(MemGet<uintptr_t>(at))}};
    std::vector<uint8_t> raw(std::clamp(p.element_size, 0, 32));
    MemRead(at, raw.data(), raw.size());
    std::string hex;
    for (auto b : raw)
        hex += std::format("{:02X}", b);
    return std::format("<{} {}>", t, hex);
}

void Reflection::Write(uintptr_t obj, const Property& p, const json& value) const
{
    const uintptr_t at = obj + p.offset;
    bool ok = false;
    if (p.type == "FloatProperty")
    {
        const float v = value.get<float>();
        ok = MemWrite(at, &v, sizeof v);
    }
    else if (p.type == "IntProperty")
    {
        const int v = value.get<int>();
        ok = MemWrite(at, &v, sizeof v);
    }
    else if (p.type == "ByteProperty")
    {
        const auto v = static_cast<uint8_t>(value.get<int>());
        ok = MemWrite(at, &v, sizeof v);
    }
    else if (p.type == "BoolProperty")
    {
        auto bits = MemGet<uint32_t>(at);
        bits = value.get<bool>() ? (bits | p.bool_mask) : (bits & ~p.bool_mask);
        ok = MemWrite(at, &bits, sizeof bits);
    }
    else
    {
        throw std::runtime_error("writing " + p.type + " is not supported");
    }
    if (!ok)
        throw std::runtime_error("write failed (address not writable)");
}
