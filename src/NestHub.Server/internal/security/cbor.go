package security

import (
	"encoding/binary"
	"unicode/utf8"
)

type cborMap map[any]any
type decoder struct{ data []byte }

func (d *decoder) take(n int) []byte {
	if n < 0 || len(d.data) < n {
		return nil
	}
	b := d.data[:n]
	d.data = d.data[n:]
	return b
}

// read accepts definite-length WebAuthn CBOR with integer or text keys.
// Bound nesting and lengths before allocation and reject ambiguous duplicate keys.
func (d *decoder) read(depth int) (any, bool) {
	if depth > 12 || len(d.data) == 0 {
		return nil, false
	}
	h := d.take(1)[0]
	kind := h >> 5
	n := int(h & 31)
	switch n {
	case 24, 25, 26, 27:
		b := d.take(1 << (n - 24))
		if b == nil {
			return nil, false
		}
		var field [8]byte
		copy(field[8-len(b):], b)
		v := binary.BigEndian.Uint64(field[:])
		if v > 0x7fffffff {
			return nil, false
		}
		n = int(v)
	case 28, 29, 30, 31:
		return nil, false
	}
	switch kind {
	case 0:
		return n, true
	case 1:
		return -1 - n, true
	case 2, 3:
		b := d.take(n)
		if b == nil {
			return nil, false
		}
		if kind == 2 {
			return b, true
		}
		return string(b), utf8.Valid(b)
	case 4:
		if n > 1024 {
			return nil, false
		}
		var a []any
		for range n {
			v, ok := d.read(depth + 1)
			if !ok {
				return nil, false
			}
			a = append(a, v)
		}
		return a, true
	case 5:
		if n > 256 {
			return nil, false
		}
		m := cborMap{}
		for range n {
			k, ok := d.read(depth + 1)
			if !ok {
				return nil, false
			}
			switch k.(type) {
			case string, int:
			default:
				return nil, false
			}
			if _, exists := m[k]; exists {
				return nil, false
			}
			v, ok := d.read(depth + 1)
			if !ok {
				return nil, false
			}
			m[k] = v
		}
		return m, true
	case 7:
		if h == 0xf4 || h == 0xf5 {
			return h == 0xf5, true
		}
		if h == 0xf6 {
			return nil, true
		}
	}
	return nil, false
}
func (d *decoder) object() cborMap { v, _ := d.read(0); m, _ := v.(cborMap); return m }
