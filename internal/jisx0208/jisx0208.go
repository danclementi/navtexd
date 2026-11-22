// Package jisx0208 maps the two-byte codes of JIS X 0208 (the Japanese character set of kana, kanji and symbols) to
// Unicode. It is used for the Japanese national NAVTEX service (424 kHz), whose text is sent in this code.
package jisx0208

// Rune returns the character of a two-byte code. Both bytes are in the range 0x21 to 0x7E (row and cell, each plus
// 0x20). ok is false for a code outside the table or for an empty cell.
func Rune(b1, b2 byte) (r rune, ok bool) {
	if b1 < 0x21 || b1 > 0x7e || b2 < 0x21 || b2 > 0x7e {
		return 0, false
	}
	i := (int(b1)-0x21)*94 + int(b2) - 0x21
	n := 0
	for _, c := range table { // the table is a string of 8836 characters; walk to the cell (rows are short, so this is cheap enough)
		if n == i {
			return c, c != '�'
		}
		n++
	}
	return 0, false
}
