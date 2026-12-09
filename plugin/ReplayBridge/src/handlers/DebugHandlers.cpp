#include "pch.h"
#include "Bridge.h"

#include <psapi.h>
#pragma comment(lib, "psapi.lib")

// Read-only memory inspection for reverse engineering game state the SDK does
// not wrap (e.g. the Replay FX settings). Disabled unless the
// `replaybridge_debug` cvar is 1. Every read is SEH-guarded: a bad address
// yields an error, never a crash.

namespace
{
// SafeRead copies n bytes, returning false on an access violation.
// (No C++ objects with destructors may live in this frame because of __try.)
bool SafeRead(const void* src, void* dst, size_t n)
{
    __try
    {
        memcpy(dst, src, n);
        return true;
    }
    __except (EXCEPTION_EXECUTE_HANDLER)
    {
        return false;
    }
}

bool Readable(const MEMORY_BASIC_INFORMATION& mbi)
{
    if (mbi.State != MEM_COMMIT || (mbi.Protect & (PAGE_GUARD | PAGE_NOACCESS)))
        return false;
    constexpr DWORD readable = PAGE_READONLY | PAGE_READWRITE | PAGE_WRITECOPY | PAGE_EXECUTE_READ |
                               PAGE_EXECUTE_READWRITE | PAGE_EXECUTE_WRITECOPY;
    return (mbi.Protect & readable) != 0;
}

uintptr_t ParseAddress(const json& j)
{
    if (j.is_number_unsigned() || j.is_number_integer())
        return j.get<uintptr_t>();
    auto s = j.get<std::string>();
    return static_cast<uintptr_t>(std::stoull(s, nullptr, 16));
}

std::string HexAddr(uintptr_t a)
{
    return std::format("0x{:X}", a);
}

std::string Printable(const uint8_t* p, size_t n)
{
    std::string out;
    for (size_t i = 0; i < n; ++i)
        out.push_back(p[i] >= 32 && p[i] < 127 ? static_cast<char>(p[i]) : '.');
    return out;
}

void RequireDebug(const Bridge& b)
{
    auto c = b.cv->getCvar("replaybridge_debug");
    if (c.IsNull() || !c.getBoolValue())
        throw RpcError(rpc::kUnavailable, "debug methods are disabled (set replaybridge_debug 1)");
}

std::atomic<int> g_active_scans{0};

struct Needle
{
    std::vector<uint8_t> bytes;
    std::string kind;
};
} // namespace

void WaitForDebugScans()
{
    for (int i = 0; i < 300 && g_active_scans > 0; ++i)
        std::this_thread::sleep_for(std::chrono::milliseconds(100));
}

void RegisterDebugHandlers(Bridge& b)
{
    b.cv->registerCvar("replaybridge_debug", "0", "Enable ReplayBridge debug.* memory inspection RPCs", false, true, 0, true, 1, false);

    b.rpc.Register("debug.targets", "Addresses of known game objects and the game module (debug)", [&b](const json&, const Responder& r) {
        RequireDebug(b);
        json out = json::object();
        MODULEINFO mi{};
        HMODULE exe = GetModuleHandleW(nullptr);
        GetModuleInformation(GetCurrentProcess(), exe, &mi, sizeof(mi));
        out["module"] = {{"base", HexAddr(reinterpret_cast<uintptr_t>(mi.lpBaseOfDll))}, {"size", mi.SizeOfImage}};
        auto add = [&](const char* name, uintptr_t addr) {
            if (addr)
                out[name] = HexAddr(addr);
        };
        add("camera", b.gw->GetCamera().memory_address);
        auto pc = b.gw->GetPlayerController();
        add("player_controller", pc.memory_address);
        if (!pc.IsNull())
        {
            auto hud = pc.GetSpectatorHud();
            add("spectator_hud", hud.memory_address);
            if (!hud.IsNull())
            {
                // ReplayViewerDataWrapper inherits ObjectWrapper privately; its
                // base (holding the object address) sits at offset 0.
                const auto viewer = hud.GetViewerData();
                add("viewer_data", *reinterpret_cast<const uintptr_t*>(&viewer));
            }
        }
        if (b.gw->IsInReplay())
        {
            auto rs = b.gw->GetGameEventAsReplay();
            add("game_event", rs.memory_address);
            if (!rs.IsNull())
            {
                add("replay", rs.GetReplay().memory_address);
                add("world_info", rs.GetWorldInfo().memory_address);
                add("ball", rs.GetBall().memory_address);
            }
        }
        r.Ok(out);
    });

    b.rpc.Register("reflect.status", "Initialise reflection and report the calibrated layout (debug)", [&b](const json&, const Responder& r) {
        RequireDebug(b);
        const auto& l = b.Reflect().GetLayout();
        r.Ok({{"gnames", HexAddr(l.gnames)}, {"gobjects", HexAddr(l.gobjects)}, {"next", l.next}, {"children", l.children},
              {"super_field", l.super_field}, {"element_size", l.element_size}, {"prop_offset", l.prop_offset},
              {"bool_mask", l.bool_mask}, {"struct_ptr", l.struct_ptr}});
    });

    b.rpc.Register("reflect.find", "Live instances of a class {class, limit=20} (debug)", [&b](const json& p, const Responder& r) {
        RequireDebug(b);
        auto& rf = b.Reflect();
        const auto cls = Param<std::string>(p, "class");
        const auto klass = rf.FindClass(cls);
        if (!klass)
            throw RpcError(rpc::kInvalidParams, "no class named " + cls);
        json out = json::array();
        for (auto o : rf.Instances(klass, ParamOr<size_t>(p, "limit", 20)))
            out.push_back({{"address", HexAddr(o)}, {"path", rf.PathOf(o)}, {"class", rf.ClassNameOf(o)}});
        r.Ok(out);
    });

    b.rpc.Register("reflect.props", "Properties of {address} or {class} {filter?} (debug)", [&b](const json& p, const Responder& r) {
        RequireDebug(b);
        auto& rf = b.Reflect();
        const uintptr_t klass = p.contains("class") ? rf.FindClass(p["class"].get<std::string>()) : rf.ClassOf(ParseAddress(p.at("address")));
        if (!klass)
            throw RpcError(rpc::kInvalidParams, "class not found");
        const auto filter = ParamOr<std::string>(p, "filter", "");
        json out = json::array();
        for (const auto& prop : rf.Properties(klass))
        {
            if (!filter.empty() && prop.name.find(filter) == std::string::npos && prop.owner.find(filter) == std::string::npos)
                continue;
            out.push_back({{"name", prop.name}, {"type", prop.type}, {"owner", prop.owner}, {"offset", prop.offset}, {"size", prop.element_size}});
        }
        r.Ok(out);
    });

    b.rpc.Register("reflect.get", "Read properties of {address} {props?: [names], owner?, depth=1} (debug)", [&b](const json& p, const Responder& r) {
        RequireDebug(b);
        auto& rf = b.Reflect();
        const uintptr_t obj = ParseAddress(p.at("address"));
        const auto owner = ParamOr<std::string>(p, "owner", "");
        const auto depth = ParamOr<int>(p, "depth", 1);
        std::set<std::string> want;
        if (p.contains("props"))
            for (const auto& n : p["props"])
                want.insert(n.get<std::string>());
        json out = json::object();
        for (const auto& prop : rf.Properties(rf.ClassOf(obj)))
        {
            if (!want.empty() && !want.contains(prop.name))
                continue;
            if (!owner.empty() && prop.owner != owner)
                continue;
            out[prop.name] = rf.Read(obj, prop, depth);
        }
        r.Ok({{"object", rf.PathOf(obj)}, {"class", rf.ClassNameOf(obj)}, {"values", out}});
    });

    b.rpc.Register("reflect.set", "Write a Float/Int/Byte/Bool property {address, prop, value} (debug)", [&b](const json& p, const Responder& r) {
        RequireDebug(b);
        auto& rf = b.Reflect();
        const uintptr_t obj = ParseAddress(p.at("address"));
        const auto name = Param<std::string>(p, "prop");
        auto prop = rf.FindProperty(rf.ClassOf(obj), name);
        if (!prop)
            throw RpcError(rpc::kInvalidParams, "no property " + name);
        rf.Write(obj, *prop, p.at("value"));
        r.Ok({{"prop", name}, {"value", rf.Read(obj, *prop, 1)}});
    });

    b.rpc.Register("reflect.funcs", "Functions of {class} or {address} with their parameters {filter?} (debug)", [&b](const json& p, const Responder& r) {
        RequireDebug(b);
        auto& rf = b.Reflect();
        const uintptr_t klass = p.contains("class") ? rf.FindClass(p["class"].get<std::string>()) : rf.ClassOf(ParseAddress(p.at("address")));
        if (!klass)
            throw RpcError(rpc::kInvalidParams, "class not found");
        const auto filter = ParamOr<std::string>(p, "filter", "");
        json out = json::object();
        for (const auto& [name, fn] : rf.Functions(klass))
        {
            if (!filter.empty() && name.find(filter) == std::string::npos)
                continue;
            json params = json::array();
            for (const auto& prop : rf.Properties(fn))
                params.push_back(prop.name + ":" + prop.type.substr(0, prop.type.size() - 8));
            out[name] = params;
        }
        r.Ok(out);
    });

    b.rpc.Register("reflect.call", "Call {function} on {address} with {args: {param: value}} via ProcessEvent (debug)", [&b](const json& p, const Responder& r) {
        RequireDebug(b);
        auto& rf = b.Reflect();
        const uintptr_t obj = ParseAddress(p.at("address"));
        const auto name = Param<std::string>(p, "function");
        const auto fn = rf.FindFunction(rf.ClassOf(obj), name);
        if (!fn)
            throw RpcError(rpc::kInvalidParams, "no function " + name + " on " + rf.ClassNameOf(obj));
        try
        {
            r.Ok({{"function", rf.PathOf(fn)}, {"params", rf.Call(obj, fn, p.value("args", json::object()))}});
        }
        catch (const std::runtime_error& e)
        {
            throw RpcError(rpc::kInvalidParams, e.what());
        }
    });

    b.rpc.Register("debug.read", "Read memory {address (hex), size<=4096} as hex, qwords and floats (debug)",
                   [&b](const json& p, const Responder& r) {
                       RequireDebug(b);
                       const uintptr_t addr = ParseAddress(p.at("address"));
                       const size_t size = std::min<size_t>(ParamOr<size_t>(p, "size", 256), 4096);
                       std::vector<uint8_t> buf(size);
                       if (!SafeRead(reinterpret_cast<const void*>(addr), buf.data(), size))
                           throw RpcError(rpc::kInvalidParams, "address not readable: " + HexAddr(addr));
                       json rows = json::array();
                       for (size_t off = 0; off + 8 <= size; off += 8)
                       {
                           uint64_t q;
                           float f[2];
                           memcpy(&q, &buf[off], 8);
                           memcpy(f, &buf[off], 8);
                           rows.push_back(std::format("+0x{:03X}  {:016X}  {:>12.5g} {:>12.5g}  {}", off, q, f[0], f[1], Printable(&buf[off], 8)));
                       }
                       r.Ok({{"address", HexAddr(addr)}, {"rows", rows}});
                   });

    b.rpc.Register(
        "debug.find",
        "Scan readable memory for {text} (ascii+utf16) or {u64} (hex); {max=50, image_only?} (debug, runs off the game thread)",
        [&b](const json& p, const Responder& r) {
            RequireDebug(b);
            std::vector<Needle> needles;
            if (p.contains("text"))
            {
                const auto t = p["text"].get<std::string>();
                needles.push_back({{t.begin(), t.end()}, "ascii"});
                std::vector<uint8_t> w;
                for (char c : t)
                {
                    w.push_back(static_cast<uint8_t>(c));
                    w.push_back(0);
                }
                needles.push_back({w, "utf16"});
            }
            else
            {
                const uint64_t v = ParseAddress(p.at("u64"));
                std::vector<uint8_t> bytes(8);
                memcpy(bytes.data(), &v, 8);
                needles.push_back({bytes, "u64"});
            }
            const int max_hits = ParamOr<int>(p, "max", 50);
            const bool image_only = ParamOr<bool>(p, "image_only", false);

            ++g_active_scans;
            std::thread([r, needles = std::move(needles), max_hits, image_only] {
                json hits = json::array();
                const auto start = std::chrono::steady_clock::now();
                std::vector<uint8_t> buf(1 << 20);
                uintptr_t addr = 0x10000;
                MEMORY_BASIC_INFORMATION mbi{};
                size_t scanned = 0;
                bool truncated = false;
                while (VirtualQuery(reinterpret_cast<void*>(addr), &mbi, sizeof(mbi)) == sizeof(mbi))
                {
                    const auto base = reinterpret_cast<uintptr_t>(mbi.BaseAddress);
                    const uintptr_t end = base + mbi.RegionSize;
                    if (Readable(mbi) && (!image_only || mbi.Type == MEM_IMAGE))
                    {
                        for (uintptr_t chunk = base; chunk < end; chunk += buf.size() - 64)
                        {
                            const size_t n = std::min<size_t>(buf.size(), end - chunk);
                            if (!SafeRead(reinterpret_cast<const void*>(chunk), buf.data(), n))
                                break;
                            scanned += n;
                            for (const auto& nd : needles)
                            {
                                auto it = buf.begin();
                                const auto stop = buf.begin() + n;
                                while ((it = std::search(it, stop, nd.bytes.begin(), nd.bytes.end())) != stop)
                                {
                                    const size_t off = it - buf.begin();
                                    const uintptr_t hit = chunk + off;
                                    // Skip the scanner's own copies of the data and needles.
                                    auto inside = [hit](const void* p, size_t len) {
                                        const auto s = reinterpret_cast<uintptr_t>(p);
                                        return hit >= s && hit < s + len;
                                    };
                                    bool self = inside(buf.data(), buf.size());
                                    for (const auto& other : needles)
                                        self = self || inside(other.bytes.data(), other.bytes.size());
                                    if (self)
                                    {
                                        ++it;
                                        continue;
                                    }
                                    const size_t ctx0 = off >= 32 ? off - 32 : 0;
                                    const size_t ctx1 = std::min(n, off + nd.bytes.size() + 64);
                                    hits.push_back({{"address", HexAddr(chunk + off)},
                                                    {"kind", nd.kind},
                                                    {"region", mbi.Type == MEM_IMAGE ? "image" : mbi.Type == MEM_MAPPED ? "mapped" : "private"},
                                                    {"context", Printable(&buf[ctx0], ctx1 - ctx0)}});
                                    if (static_cast<int>(hits.size()) >= max_hits)
                                    {
                                        truncated = true;
                                        goto done;
                                    }
                                    ++it;
                                }
                            }
                            if (n < buf.size())
                                break;
                        }
                    }
                    if (std::chrono::steady_clock::now() - start > std::chrono::seconds(20))
                    {
                        truncated = true;
                        break;
                    }
                    addr = end;
                    if (addr < base)
                        break;
                }
            done:
                r.Ok({{"hits", hits},
                      {"truncated", truncated},
                      {"scanned_mb", scanned >> 20},
                      {"seconds", std::chrono::duration<float>(std::chrono::steady_clock::now() - start).count()}});
                --g_active_scans;
            }).detach();
        });
}
