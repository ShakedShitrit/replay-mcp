package replayfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"unicode/utf16"
)

// Header is the metadata block at the start of a .replay file: everything the
// game writes up front (players, stats, goals, map). Positions, the clock and
// touches live in the network stream, which the in-game plugin reads instead.
type Header struct {
	EngineVersion   uint32 `json:"engine_version"`
	LicenseeVersion uint32 `json:"licensee_version"`
	NetVersion      uint32 `json:"net_version,omitempty"`
	GameType        string `json:"game_type"`
	// Properties holds every header property, decoded generically.
	Properties map[string]any `json:"-"`
}

// maxHeaderSize guards against reading garbage as a header length.
const maxHeaderSize = 16 << 20

// ReadHeader parses the header of the .replay file at path.
func ReadHeader(path string) (*Header, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var pre [8]byte
	if _, err := io.ReadFull(f, pre[:]); err != nil {
		return nil, fmt.Errorf("read header size: %w", err)
	}
	size := binary.LittleEndian.Uint32(pre[:4])
	if size == 0 || size > maxHeaderSize {
		return nil, fmt.Errorf("not a replay file (header size %d)", size)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(f, body); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	return parseHeader(body)
}

func parseHeader(body []byte) (*Header, error) {
	r := &reader{buf: body}
	h := &Header{
		EngineVersion:   r.u32(),
		LicenseeVersion: r.u32(),
	}
	if h.EngineVersion >= 866 && h.LicenseeVersion >= 18 {
		h.NetVersion = r.u32()
	}
	h.GameType = r.str()
	h.Properties = r.props(0)
	if r.err != nil {
		return nil, fmt.Errorf("parse header at byte %d: %w", r.pos, r.err)
	}
	return h, nil
}

// reader decodes little-endian Unreal serialisation, latching the first error.
type reader struct {
	buf []byte
	pos int
	err error
}

var errShort = errors.New("unexpected end of header")

func (r *reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || r.pos+n > len(r.buf) {
		r.err = errShort
		return nil
	}
	b := r.buf[r.pos : r.pos+n]
	r.pos += n
	return b
}

func (r *reader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *reader) i32() int32 { return int32(r.u32()) }

func (r *reader) u64() uint64 {
	if b := r.take(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (r *reader) f32() float32 { return math.Float32frombits(r.u32()) }

// str reads an FString: int32 length (negative = UTF-16 code units), null-terminated.
func (r *reader) str() string {
	n := int(r.i32())
	switch {
	case r.err != nil || n == 0:
		return ""
	case n < 0:
		b := r.take(-n * 2)
		if b == nil {
			return ""
		}
		units := make([]uint16, -n)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(b[i*2:])
		}
		return trimNull(string(utf16.Decode(units)))
	default:
		b := r.take(n)
		if b == nil {
			return ""
		}
		// Windows-1252 in practice; map bytes 1:1 to runes (exact for ASCII and Latin-1).
		rs := make([]rune, len(b))
		for i, c := range b {
			rs[i] = rune(c)
		}
		return trimNull(string(rs))
	}
}

func trimNull(s string) string {
	for len(s) > 0 && s[len(s)-1] == 0 {
		s = s[:len(s)-1]
	}
	return s
}

const maxPropDepth = 8

// props reads a property list terminated by "None".
func (r *reader) props(depth int) map[string]any {
	out := map[string]any{}
	if depth > maxPropDepth {
		r.err = errors.New("property nesting too deep")
		return out
	}
	for r.err == nil {
		key := r.str()
		if key == "None" || key == "" {
			return out
		}
		kind := r.str()
		size := int(r.u64() & 0xffffffff) // int32 size + int32 array index
		out[key] = r.value(kind, size, depth)
	}
	return out
}

func (r *reader) value(kind string, size, depth int) any {
	switch kind {
	case "IntProperty":
		return int(r.i32())
	case "StrProperty", "NameProperty":
		return r.str()
	case "FloatProperty":
		return float64(r.f32())
	case "BoolProperty":
		return r.u8() != 0
	case "QWordProperty":
		return r.u64()
	case "ByteProperty":
		enum := r.str()
		switch enum {
		case "OnlinePlatform_Steam", "OnlinePlatform_PS4":
			return enum
		case "None":
			// Plain byte (no enum type): the value is raw, `size` bytes long.
			if size == 1 {
				return int(r.u8())
			}
			r.take(size)
			return nil
		}
		return r.str()
	case "ArrayProperty":
		n := int(r.i32())
		if n < 0 || n > 100000 {
			r.err = fmt.Errorf("bad array length %d", n)
			return nil
		}
		items := make([]map[string]any, 0, n)
		for i := 0; i < n && r.err == nil; i++ {
			items = append(items, r.props(depth+1))
		}
		return items
	case "StructProperty":
		name := r.str()
		p := r.props(depth + 1)
		p["_struct"] = name
		return p
	default:
		r.take(size)
		return nil
	}
}
