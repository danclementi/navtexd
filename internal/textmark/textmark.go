// Package textmark holds the characters that the decoders print where a received character cannot be shown as itself,
// and what each of them means. Every package that reads decoded text asks here rather than keeping its own list.
//
//   - '~' (or '*', the decoder.unreadable option): the character could not be read.
//   - The figure marks: in the figures shift the letters D, F, G, H and J have no figure that NAVTEX text uses; the soft
//     decoder prints '$', '!', '&', '#' and ';' for them, so that text decoded in the wrong shift can be turned back into
//     the letters without loss (sitor.Reverse). The hard framing prints '!', '&' and '£' for F, G and H.
//   - '@': the two copies of a character were each valid but different (the soft decoder).
//
// None of these is a character of real NAVTEX text, so for reading (identification, autocorrection, the end of a message)
// a mark is as unreadable as '~': IsUnreadable says so for all but '@', which was printed as '!' before the marks and
// never counted as unreadable.
package textmark

const (
	Tilde    = '~' // an unreadable character (the default)
	Star     = '*' // an unreadable character (decoder.unreadable = star)
	Conflict = '@' // the two copies were each valid but different
)

var figure = map[rune]rune{'D': '$', 'F': '!', 'G': '&', 'H': '#', 'J': ';'}

// Figure gives the mark that the letter prints in the figures shift: D '$', F '!', G '&', H '#', J ';'. Second result false
// for the other letters.
func Figure(letter rune) (rune, bool) {
	m, ok := figure[letter]
	return m, ok
}

// LetterOf is the inverse of Figure; the pound sign (the hard framing's H) is read as H too.
func LetterOf(mark rune) (rune, bool) {
	if mark == '£' {
		return 'H', true
	}
	for l, m := range figure {
		if m == mark {
			return l, true
		}
	}
	return 0, false
}

// IsFigure reports whether r is one of the figure marks (the pound sign included).
func IsFigure(r rune) bool {
	_, ok := LetterOf(r)
	return ok
}

// IsUnreadable reports whether r stands for a character that cannot be read as text where it is: '~', '*' or a figure
// mark. (The conflict mark '@' is not included; see the package comment.)
func IsUnreadable(r rune) bool { return r == Tilde || r == Star || IsFigure(r) }

// IsUnreadableByte is IsUnreadable for a byte of text ('£' is not a single byte and is not matched).
func IsUnreadableByte(b byte) bool { return b < 0x80 && IsUnreadable(rune(b)) }
