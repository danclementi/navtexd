package sitor

import (
	"navtex/internal/fsk"
	"navtex/internal/jisx0208"
)

// The Japanese national NAVTEX service (424 kHz) uses the same FSK (100 Bd, 170 Hz shift) and the same repetition
// idea as the international one, but a different code: every character is a 10-unit word of seven data bits (least
// significant bit first) followed by the number of zero bits among them as a 3-bit count (most significant bit first).
// The transmitted number n is 127 minus the JIS byte (the bits are the complement of the JIS bits). The text is JIS X 0208:
// each character is two bytes, i.e. two words. Each word is sent twice, the second copy five words after the first; the
// first copies are in every other word. This framer finds the polarity and the word alignment from the check count,
// finds which words carry the first copies from their agreement with the words five places later, combines the two
// copies and prints the text. Full-width letters, digits and the ideographic space are printed as ASCII, so that the
// ZCZC header and NNNN are found like those of any other NAVTEX station.

const (
	jisWord    = 10
	jisWindow  = 400 // symbols examined to find the alignment
	jisNeed    = 28  // valid words among the 40 of the window
	jisLost    = 24  // words looked at to decide that the signal is gone
	jisLostMin = 10  // valid words needed among them
	jisHist    = 700
)

type jisSlot struct {
	code int // -1: invalid
	conf float64
}

// JISDecoder is the Framer for the Japanese 10-unit code.
type JISDecoder struct {
	cfg    Config
	events []Event
	shape  shaper

	buf  []float64
	base int64 // absolute index of buf[0]

	locked  bool
	pol     int
	start   int64 // first word of this lock
	wstart  int64 // next word to take
	words   int
	bad     int
	recent  []bool // validity of the last jisLost words
	slots   []jisSlot
	sbase   int // number of the first slot in slots
	nslot   int // slots seen since lock
	parity  int // -1 unknown, else the parity of the numbers of the slots that carry first copies
	agree   [2]int
	fv, tv  [2]int    // votes for the normal (0) and the inverted (1) polarity: from the filler words, from the rows of the text
	started bool      // polarity and parity are known and the text is being printed
	q       []jisByte // bytes waiting to be paired: a look-ahead of a few bytes settles which byte starts a character
	idle    bool      // only filler so far since the lock or the last message: an unreadable word is noise, not a character
	nextTry int64
}

func NewJISDecoder(cfg Config) *JISDecoder {
	d := &JISDecoder{cfg: cfg, parity: -1}
	d.shape.cfg, d.shape.events = &d.cfg, &d.events
	return d
}

func (d *JISDecoder) take() []Event {
	ev := d.events
	d.events = nil
	return ev
}

func (d *JISDecoder) Order() Order           { return LSB }
func (d *JISDecoder) Locked() bool           { return d.locked }
func (d *JISDecoder) SetUnshiftOnSpace(bool) {}

func (d *JISDecoder) SetConfig(c Config) []Event {
	d.cfg = c
	return nil
}

func (d *JISDecoder) SetPolarity(p Polarity) []Event {
	d.cfg.Polarity = p
	return d.Resync()
}

func (d *JISDecoder) Resync() []Event {
	d.unlock("resync")
	d.buf = d.buf[:0]
	d.base += 0
	d.nextTry = 0
	return d.take()
}

func (d *JISDecoder) Flush() []Event {
	d.unlock("end")
	d.shape.flush()
	return d.take()
}

func (d *JISDecoder) Process(syms []fsk.Symbol) []Event {
	for _, s := range syms {
		d.buf = append(d.buf, s.Soft)
		d.step()
	}
	return d.take()
}

func (d *JISDecoder) idxEnd() int64 { return d.base + int64(len(d.buf)) }

func (d *JISDecoder) step() {
	if d.locked {
		for d.wstart+jisWord <= d.idxEnd() {
			d.word(d.buf[d.wstart-d.base : d.wstart-d.base+jisWord])
			d.wstart += jisWord
			if !d.locked {
				return
			}
		}
		if cut := int(d.wstart - d.base); cut > 0 {
			d.buf = append(d.buf[:0], d.buf[cut:]...)
			d.base = d.wstart
		}
		return
	}
	if len(d.buf) > jisWindow {
		cut := len(d.buf) - jisWindow
		d.buf = append(d.buf[:0], d.buf[cut:]...)
		d.base += int64(cut)
	}
	if len(d.buf) < jisWindow || d.idxEnd() < d.nextTry {
		return
	}
	d.nextTry = d.idxEnd() + 10
	// a word and its complement are both valid, so the check cannot tell the polarity: that comes later
	bestN, bestAl := 0, 0
	for al := 0; al < jisWord; al++ {
		n := 0
		for w := al; w+jisWord <= len(d.buf); w += jisWord {
			if c, _ := jisCode(d.buf[w:w+jisWord], 1); c >= 0 {
				n++
			}
		}
		if n > bestN {
			bestN, bestAl = n, al
		}
	}
	if bestN < jisNeed {
		return
	}
	d.locked, d.pol, d.started = true, 0, false
	d.fv, d.tv = [2]int{}, [2]int{}
	switch d.cfg.Polarity {
	case PolNormal:
		d.pol = 1
	case PolInverted:
		d.pol = -1
	}
	d.wstart = d.base + int64(bestAl)
	d.start = d.wstart
	d.words, d.bad, d.recent, d.slots, d.sbase, d.nslot, d.parity, d.agree = 0, 0, nil, nil, 0, 0, -1, [2]int{}
	d.q, d.idle = nil, true
	d.step()
}

// jisCode reads one word: the code number or -1 when the count does not match, and the confidence.
func jisCode(w []float64, pol int) (int, float64) {
	v, ones, conf := 0, 0, 0.0
	for k := 0; k < 7; k++ {
		if w[k]*float64(pol) > 0 {
			v |= 1 << k
			ones++
		}
	}
	c := 0
	for k := 7; k < 10; k++ {
		c <<= 1
		if w[k]*float64(pol) > 0 {
			c |= 1
		}
	}
	for _, x := range w {
		if x < 0 {
			x = -x
		}
		conf += x
	}
	if 7-ones != c {
		return -1, conf
	}
	return v, conf
}

func (d *JISDecoder) unlock(reason string) {
	if !d.locked {
		return
	}
	d.pump(true)
	d.locked = false
	if d.started {
		d.events = append(d.events, Event{Kind: EvUnlock, Syms: d.wstart - d.start, Words: d.words, Bad: d.bad, Reason: reason})
	}
	d.nextTry = d.idxEnd() + jisWindow // a fresh window of symbols is needed
	d.buf = d.buf[:0]
	d.base = d.idxEnd()
}

func (d *JISDecoder) word(w []float64) {
	c, conf := jisCode(w, 1)
	d.words++
	if c < 0 {
		d.bad++
	}
	d.recent = append(d.recent, c >= 0)
	if len(d.recent) > jisLost {
		d.recent = d.recent[1:]
		ok := 0
		for _, b := range d.recent {
			if b {
				ok++
			}
		}
		if ok < jisLostMin {
			d.unlock("bad words")
			return
		}
	}
	n := d.nslot
	d.nslot++
	d.slots = append(d.slots, jisSlot{c, conf})
	if c >= 0 {
		switch {
		case c == 123 || c == 102:
			d.fv[0]++
		case c == 4 || c == 25:
			d.fv[1]++
		default:
			if b := 127 - c; b >= 0x21 && b <= 0x25 {
				d.tv[0]++
			}
			if c >= 0x21 && c <= 0x25 {
				d.tv[1]++
			}
		}
	}
	if n >= 5 {
		a, b := d.slot(n-5), d.slots[len(d.slots)-1]
		if a.code >= 0 && b.code >= 0 && a.code == b.code && a.code != 102 && a.code != 123 && a.code != 4 && a.code != 25 {
			d.agree[(n-5)&1]++
		}
	}
	if !d.started {
		if d.parity < 0 {
			p := 0
			if d.agree[1] > d.agree[0] {
				p = 1
			}
			if d.agree[p] >= 6 && d.agree[p] >= 3*d.agree[1-p] {
				d.parity = p
			}
		}
		if d.pol == 0 {
			switch {
			case d.fv[0] >= d.fv[1]+8:
				d.pol = 1
			case d.fv[1] >= d.fv[0]+8:
				d.pol = -1
			case d.tv[0] >= d.tv[1]*2+10:
				d.pol = 1
			case d.tv[1] >= d.tv[0]*2+10:
				d.pol = -1
			}
		}
		if d.parity >= 0 && d.pol != 0 {
			d.started = true
			d.events = append(d.events, Event{Kind: EvLock, Pol: d.pol, Align: int(d.start % jisWord)})
			for i := d.sbase; i+5 <= n; i++ { // the text so far
				if i&1 == d.parity {
					d.emitSlot(i)
				}
			}
		}
	} else if n >= 5 && (n-5)&1 == d.parity {
		d.emitSlot(n - 5)
	}
	if d.started {
		if drop := len(d.slots) - 8; drop > 0 {
			d.slots, d.sbase = d.slots[drop:], d.sbase+drop
		}
	} else if len(d.slots) > jisHist {
		d.slots, d.sbase = d.slots[100:], d.sbase+100
	}
}

func (d *JISDecoder) slot(i int) jisSlot { return d.slots[i-d.sbase] }

// emitSlot combines the copies of slot i and i+5 and passes the result on.
func (d *JISDecoder) emitSlot(i int) {
	if i < d.sbase {
		return
	}
	a, b := d.slot(i), d.slot(i+5)
	code := -1
	switch {
	case a.code >= 0 && b.code >= 0:
		code = a.code
		if a.code != b.code && b.conf > a.conf {
			code = b.code
		}
	case a.code >= 0:
		code = a.code
	case b.code >= 0:
		code = b.code
	}
	sym := d.start + int64(i)*jisWord
	if code >= 0 && d.pol < 0 {
		code = 127 - code
	}
	d.byteIn(code, sym)
}

func (d *JISDecoder) mark() string {
	if d.cfg.Unreadable == Star {
		return "*"
	}
	return "~"
}

// jisByte is one received byte of text (b = 127 minus the code number; -1: unreadable) and where it came from.
type jisByte struct {
	b   int
	sym int64
}

// byteIn takes one code number (-1: unreadable). Filler ends what came before and starts an idle stretch, in which an
// unreadable word is dropped (it cannot be told from a lost filler, and counting it would put the first character of the
// next message out of step by one byte).
func (d *JISDecoder) byteIn(code int, sym int64) {
	b := -1
	if code >= 0 {
		b = 127 - code
		if b != 13 && b != 10 && (b < 0x21 || b > 0x7e) { // filler
			d.pump(true)
			d.idle = true
			return
		}
	}
	if b < 0 && d.idle {
		return
	}
	d.idle = false
	d.q = append(d.q, jisByte{b, sym})
	d.pump(false)
}

func (d *JISDecoder) isEOL(b int) bool { return b == 13 || b == 10 }

// plausible says whether two bytes can be a character of a navigational message: kana, symbols or a level-1 kanji. Rarer
// characters (the second kanji level) are possible, but three in a row mean that the pairing is off by one.
// jisWin is how many pairs shifted() looks at.
const jisWin = 6

// pairScore says how well two bytes look like one character of this kind of text: alphanumerics (the numbers of
// positions and dates) score highest, then kana, then symbols, kanji count nothing, and a pair that cannot be a
// character counts against.
func pairScore(a, b int) int {
	valid, ok := jisPlausible(a, b)
	switch {
	case !valid:
		return 0
	case !ok:
		return -1
	case a == 0x23:
		return 3
	case a == 0x24 || a == 0x25:
		return 2
	case a == 0x21:
		return 1
	}
	return 0
}

// shifted reports whether the bytes from the second one on pair up so much better than those from the first that the first
// is a stray byte (or the lost half of a character). Pairs after a one-byte shift are mostly kanji or impossible cells,
// whereas the right pairing of figures, kana and symbols (most of what a message holds apart from kanji) scores high.
func (d *JISDecoder) shifted() bool {
	score := func(from int) (ps []int) {
		for k := from; k+1 < len(d.q) && len(ps) < jisWin; k += 2 {
			if d.isEOL(d.q[k].b) || d.isEOL(d.q[k+1].b) {
				break
			}
			ps = append(ps, pairScore(d.q[k].b, d.q[k+1].b))
		}
		return
	}
	p0, p1 := score(0), score(1)
	n := min(len(p0), len(p1))
	if n < 4 || p0[0] > 0 { // a first pair that is figures or kana is a character; the trouble may lie further on
		return false
	}
	sum := func(ps []int) (s int) {
		for _, v := range ps[:n] {
			s += v
		}
		return
	}
	return sum(p1)-sum(p0) >= 6
}

func jisPlausible(a, b int) (valid, plausible bool) {
	if a < 0 || b < 0 {
		return false, false
	}
	if (a < 0x21 || a > 0x28) && (a < 0x30 || a > 0x4f) {
		return true, false
	}
	_, ok := jisx0208.Rune(byte(a), byte(b))
	return true, ok
}

// pump pairs the waiting bytes and prints the characters. Unless final, it keeps seven bytes of look-ahead, and when the
// next three pairs are all implausible while the three pairs one byte further on are all plausible, the first byte is a
// stray (a lost or doubled code) and is dropped.
func (d *JISDecoder) pump(final bool) {
	for len(d.q) > 0 {
		h := d.q[0]
		switch h.b {
		case 13:
			d.q = d.q[1:]
			continue
		case 10:
			d.q = d.q[1:]
			d.shape.put("\n", h.sym)
			continue
		}
		eol := false
		for _, x := range d.q[:min(len(d.q), 2*jisWin+1)] {
			if d.isEOL(x.b) {
				eol = true
			}
		}
		if !final && !eol && len(d.q) < 2*jisWin+1 {
			return
		}
		if len(d.q) < 2 {
			d.q = nil // a lone first byte at the end of a message
			return
		}
		if d.isEOL(d.q[1].b) { // the second half of the character is missing
			d.shape.put(d.mark(), h.sym)
			d.q = d.q[1:]
			continue
		}
		if d.shifted() { // an extra or a lost byte put the pairs out of step: drop the first byte
			d.q = d.q[1:]
			continue
		}
		if !eol && len(d.q) >= 7 {
			bad, good := 0, 0
			for k := 0; k < 3; k++ {
				if v, p := jisPlausible(d.q[2*k].b, d.q[2*k+1].b); v && !p {
					bad++
				}
				if _, p := jisPlausible(d.q[2*k+1].b, d.q[2*k+2].b); p {
					good++
				}
			}
			if bad == 3 && good == 3 {
				d.q = d.q[1:]
				continue
			}
		}
		if r, ok := jisx0208.Rune(byte(max(h.b, 0)), byte(max(d.q[1].b, 0))); h.b >= 0 && d.q[1].b >= 0 && ok {
			d.shape.put(string(JISNormalize(r)), h.sym)
		} else {
			d.shape.put(d.mark(), h.sym)
		}
		d.q = d.q[2:]
	}
}

// JISNormalize turns the full-width letters and digits and the ideographic space into ASCII.
func JISNormalize(r rune) rune {
	switch {
	case r >= 0xff21 && r <= 0xff3a, r >= 0xff41 && r <= 0xff5a, r >= 0xff10 && r <= 0xff19:
		return r - 0xff00 + 0x20
	case r == 0x3000:
		return ' '
	}
	return r
}
