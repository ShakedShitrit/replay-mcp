"""Read a Windows minidump (.dmp) without a debugger: the exception, the crashing thread's stack
as module+offset return addresses, and the modules loaded outside the Windows folder.

    python scripts/minidump-stack.py <file.dmp>

Rocket League writes these to Documents\\My Games\\Rocket League\\TAGame\\Logs when it crashes (not
every crash leaves one). Pure Python, no dependencies. User names in module paths are masked.
"""
import collections
import struct
import sys

BS = chr(92)


def main(path):
    f = open(path, "rb").read()
    sig, _ver, nstreams, dirrva = struct.unpack_from("<4sIII", f, 0)
    if sig != b"MDMP":
        sys.exit("not a minidump")
    streams = {}
    for i in range(nstreams):
        t, size, rva = struct.unpack_from("<III", f, dirrva + 12 * i)
        streams[t] = (size, rva)

    def wstr(rva):
        n, = struct.unpack_from("<I", f, rva)
        return f[rva + 4:rva + 4 + n].decode("utf-16le")

    mods = []  # (base, size, full path)
    if 4 in streams:
        n, = struct.unpack_from("<I", f, streams[4][1])
        for i in range(n):
            o = streams[4][1] + 4 + i * 108
            base, size, _cs, _ts, nrva = struct.unpack_from("<QIIII", f, o)
            mods.append((base, size, wstr(nrva)))

    def modof(a):
        for b, s, p in mods:
            if b <= a < b + s:
                return p.split(BS)[-1], a - b
        return None

    tid = rsp = None
    if 6 in streams:
        o = streams[6][1]
        tid, = struct.unpack_from("<I", f, o)
        code, _flags, _rec, addr, _np = struct.unpack_from("<IIQQI", f, o + 8)
        info = struct.unpack_from("<15Q", f, o + 8 + 32)
        _ctxsize, ctxrva = struct.unpack_from("<II", f, o + 8 + 152)
        rip, = struct.unpack_from("<Q", f, ctxrva + 0xF8)
        rsp, = struct.unpack_from("<Q", f, ctxrva + 0x98)
        kind = {0: "read", 1: "write", 8: "execute"}.get(info[0], str(info[0]))
        print("exception %#x at %#x -> %s; thread %d" % (code, addr, modof(addr) or "NOT IN ANY MODULE", tid))
        print("  access: %s of %#x" % (kind, info[1]))
        print("  RIP %#x -> %s" % (rip, modof(rip) or "NOT IN ANY MODULE"))

    threads = {}
    if 3 in streams:
        n, = struct.unpack_from("<I", f, streams[3][1])
        for i in range(n):
            o = streams[3][1] + 4 + i * 48
            t, = struct.unpack_from("<I", f, o)
            start, dsz, drva = struct.unpack_from("<QII", f, o + 24)
            threads[t] = (start, dsz, drva)
    if tid in threads and rsp:
        start, dsz, drva = threads[tid]
        stack = f[drva:drva + dsz]
        print("\nreturn-address-like values on the crashing thread's stack (from RSP up):")
        seen = collections.Counter()
        shown = 0
        for off in range(max(0, rsp - start), len(stack) - 7, 8):
            v, = struct.unpack_from("<Q", stack, off)
            m = modof(v)
            if m:
                seen[m[0]] += 1
                if shown < 60:
                    print("  rsp+%#06x  %s+%#x" % (off - (rsp - start), m[0], m[1]))
                    shown += 1
        print("modules on that stack:", dict(seen))

    win = ("c:" + BS + "windows" + BS)
    third = [p for _b, _s, p in mods if not p.lower().startswith(win)]
    print("\n%d modules loaded, %d outside the Windows folder:" % (len(mods), len(third)))
    for p in third:
        parts = p.split(BS)
        if len(parts) > 3 and parts[1].lower() == "users":
            parts[2] = "<user>"
        print("  " + BS.join(parts))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    main(sys.argv[1])
