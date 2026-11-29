package softlock

// combiner decides one character from its two copies by adding their soft values bit by bit, and keeps the
// letters/figures shift state between characters.
type combiner struct {
	letters bool
	eol     bool // a line end returns to the letters shift (Chinese text: the digits of the header come in the figures shift, the text is all letters)
	marks   bool // letters that have no figure print a mark that says which letter it was (FigureMark), and a conflict prints ConflictMark
}

// newCombiner makes a combiner. eol is the Chinese-text setting (UnshiftOnLine); it also turns on the lossless marks for the
// letters D, F, G, H and J in the figures shift, because that is where a misread shift has to be undone by hand.
// TODO(marks): switch the marks on for the other channels too (see docs/SERVER_DESIGN.md, "lossless figures marks").
func newCombiner(eol bool) combiner { return combiner{letters: true, eol: eol, marks: eol} }

// ConflictMark is printed (with marks on) where the two copies of a character each look valid but differ. It is not '!' (that is
// the mark of F in the figures shift) and not '?' (the figure of B).
const ConflictMark = '@'

// FigureMark gives what a letter prints in the figures shift where the standard assigns no figure: D '$', F '!', G '&',
// H '#', J ';'. Second result false for the other letters.
func FigureMark(letter rune) (rune, bool) {
	m, ok := figureMarks[letter]
	return m, ok
}

var figureMarks = map[rune]rune{'D': '$', 'F': '!', 'G': '&', 'H': '#', 'J': ';'}

// LetterOfMark is the inverse of FigureMark.
func LetterOfMark(mark rune) (rune, bool) {
	for l, m := range figureMarks {
		if m == mark {
			return l, true
		}
	}
	return 0, false
}

// combine returns the character to print for the pair (dx, rx: seven soft values each, first bit first, positive = 1).
// ok is false when the pair prints nothing (a pair of phasing signals, a shift, idle filler). '~' means an error; '!'
// means the two copies each looked like a valid but different character.
func (c *combiner) combine(dxSoft, rxSoft *[7]float64) (ch rune, ok bool) {
	dx, rx := hardCode(dxSoft), hardCode(rxSoft)
	if isPhasing(dx) && isPhasing(rx) {
		return 0, false
	}
	var sum [7]float64
	for i := range sum {
		sum[i] = dxSoft[i] + rxSoft[i]
	}
	code := hardCode(&sum)
	switch weight(code) {
	case 4:
		return c.decode(code)
	case 3, 5:
		if fixed, found := correctSingleBit(code, &sum); found {
			return c.decode(fixed)
		}
	}
	dxValid, rxValid := weight(dx) == 4, weight(rx) == 4
	var chosen Code
	switch {
	case dxValid && rxValid && dx == rx:
		chosen = dx
	case dxValid && rxValid:
		if c.marks {
			return ConflictMark, true
		}
		return '!', true
	case dxValid:
		chosen = dx
	case rxValid:
		chosen = rx
	default:
		return '~', true
	}
	return c.decode(chosen)
}

func (c *combiner) decode(code Code) (rune, bool) {
	switch controlOf(code) {
	case ctlLetters:
		c.letters = true
		return 0, false
	case ctlFigures:
		c.letters = false
		return 0, false
	case ctlCR:
		c.letters = c.letters || c.eol
		return '\r', true
	case ctlLF:
		c.letters = c.letters || c.eol
		return '\n', true
	case ctlSpace:
		return ' ', true
	case ctlBlank:
		return 0, false
	}
	if c.marks && !c.letters {
		for _, t := range traffic {
			if t.code == code {
				if m, ok := figureMarks[t.letter]; ok {
					return m, true // (J too: the bell is not printed without marks)
				}
			}
		}
	}
	if r := printable(code, c.letters); r != 0 {
		return r, true
	}
	return '~', true
}

// correctSingleBit repairs a code of weight 3 or 5 by flipping the least certain bit that makes it a valid code (the
// earlier one if two are equally uncertain).
func correctSingleBit(code Code, combined *[7]float64) (Code, bool) {
	var flipOnes bool
	switch weight(code) {
	case 3:
		flipOnes = false
	case 5:
		flipOnes = true
	default:
		return 0, false
	}
	found := false
	var bestConf float64
	var best Code
	for i, v := range combined {
		mask := Code(1) << (6 - i)
		if (code&mask != 0) != flipOnes {
			continue
		}
		flipped := code ^ mask
		if !isValid(flipped) {
			continue
		}
		conf := v
		if conf < 0 {
			conf = -conf
		}
		if !found || conf < bestConf {
			found, bestConf, best = true, conf, flipped
		}
	}
	return best, found
}
