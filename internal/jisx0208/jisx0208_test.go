package jisx0208

import "testing"

func TestRune(t *testing.T) {
	for _, c := range []struct {
		b1, b2 byte
		want   rune
	}{
		{0x24, 0x22, 'あ'}, {0x25, 0x22, 'ア'}, {0x46, 0x7c, '日'}, {0x37, 0x6e, '月'}, {0x23, 0x41, 'Ａ'}, {0x23, 0x30, '０'},
		{0x21, 0x21, '　'}, {0x30, 0x21, '亜'}, {0x74, 0x26, '熙'},
	} {
		got, ok := Rune(c.b1, c.b2)
		if !ok || got != c.want {
			t.Errorf("Rune(%#x,%#x) = %q %v, want %q", c.b1, c.b2, got, ok, c.want)
		}
	}
	for _, c := range [][2]byte{{0x20, 0x21}, {0x21, 0x7f}, {0x75, 0x21}, {0x00, 0x00}} {
		if r, ok := Rune(c[0], c[1]); ok {
			t.Errorf("Rune(%#x,%#x) = %q, want nothing", c[0], c[1], r)
		}
	}
}
