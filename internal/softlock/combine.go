package softlock

import "navtex/internal/textmark"

// combiner decides one character from its two copies by adding their soft values bit by bit, and keeps the
// letters/figures shift state between characters.
type combiner struct {
	letters bool
	errs    int  // unreadable characters in a row
	marks   int  // figure marks (the letters D F G H J received in the figures shift) since the last shift code
	keep    bool // the reference decoder: the shift changes only with the shift codes (and eol); see fadeUnshift
	eol     bool // a line end returns to the letters shift (Chinese text: the digits of the header come in the figures shift, the text is all letters)
}

// newCombiner makes a combiner. eol is the Chinese-text setting (UnshiftOnLine), keep is KeepShift. In the figures shift the letters that
// have no figure print a mark that says which letter it was (textmark.Figure), and a conflict prints textmark.Conflict, on
// every channel: text decoded in the wrong shift can then be turned back into its letters without loss.
func newCombiner(eol, keep bool) combiner { return combiner{letters: true, eol: eol, keep: keep} }

// Back to the letters shift when the shift state can no longer be trusted. A fade or a burst of noise can take the
// LTRS that ends a number, and the soft lock holds on through it: without this, the rest of the message would print in
// figures ("#-+-4$97'" for HAZARDOUS). Both rules were measured on the evaluation clips (from three start offsets):
// they gain vocabulary words and complete messages, lose none, and leave the real numbers alone. Reset after a single
// unreadable character, or at the first mark, does cut real numbers in noise ("28/06Z", "281133 UTC").
const (
	fadeUnshift = 2 // unreadable characters in a row (a fade, a burst): the shift was probably lost with them
	markUnshift = 2 // figure marks in one figures run: the letters D F G H J have no use as figures, so this is text
)

// note keeps the count of unreadable characters in a row.
func (c *combiner) note(ch rune, ok bool) (rune, bool) {
	if !ok {
		return ch, ok
	}
	if ch == '~' || ch == textmark.Conflict {
		if c.errs++; c.errs >= fadeUnshift && !c.keep {
			c.letters = true
		}
	} else {
		c.errs = 0
	}
	return ch, ok
}

// combine returns the character to print for the pair (dx, rx: seven soft values each, first bit first, positive = 1).
// ok is false when the pair prints nothing (a pair of phasing signals, a shift, idle filler). '~' means an error; '!'
// means the two copies each looked like a valid but different character.
func (c *combiner) combine(dxSoft, rxSoft *[7]float64) (rune, bool) {
	return c.note(c.pick(dxSoft, rxSoft))
}

// pick is combine without the fade rule.
func (c *combiner) pick(dxSoft, rxSoft *[7]float64) (ch rune, ok bool) {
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
		return textmark.Conflict, true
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
		c.letters, c.marks = true, 0
		return 0, false
	case ctlFigures:
		c.letters, c.marks = false, 0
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
	if !c.letters {
		for _, t := range traffic {
			if t.code == code {
				if m, ok := textmark.Figure(t.letter); ok {
					if c.marks++; c.marks >= markUnshift && !c.keep {
						c.letters = true // (see markUnshift) this one and what follows print as letters
						return t.letter, true
					}
					return m, true // (J too: its figure is the bell, which is not printed)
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
