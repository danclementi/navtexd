package gbcode

import (
	"strings"
	"testing"

	"navtex/internal/sitor"
)

// A Tianjin message (486 kHz, record 0x3189 of the author's log) whose figures shift is never left: after "...CWWEMD" the rest
// of the long body line and the two lines after it come out as figures and symbols. Each "AH" (the start of the digits and
// symbols of the Chinese code) is "-" and the figures shift of H. Before the marks the soft decoder printed that H as "~", so
// reversing the stretch left an unreadable letter in nearly every unit; now it prints "#" and the reversed text is letters.
func TestReverseOfFigureShiftedStretchGivesCoordinates(t *testing.T) {
	l9 := "DUSDNMEBKAIDAHXAIEAHUAHXAIBAAACKEDMMAAAAHXAHVAHXAIBEZJAHWAHWHDRAHXAHVFNAAHVAHVAHVAHVFSWHKWAHWAHWHDRAHXAIBFNAAHXAHZAHVAHVFSWCZXFPSDMMDKXDEGCXACNCGLPENNGJICWWEMD.'~..~?/~:~~6365~5-~'9~6~~~~)?~)?---3-'~("
	l10 := "9~5~~,2-------~2----~6-83-~'-8--~/-~5-8?-~6-8+-~7-~2-~2-83-~'-8--~=-~5-~/-~/-81-------~/----~6-83-~'-8--~6-~5-8~-8+-~7-~2-~2-83-~'-8--~/-~5-~/-8?-81-------~6----~6-83-~'-8--~/-~5-8--8?-8+-~7-~2-~2-83-"
	// What the decoder prints now: the H of every "AH" (in the figures shift: "-" and the unreadable mark) is "#". The other
	// unreadable characters of the record (about one in seven) stay "~": they are really lost.
	l9, l10 = strings.ReplaceAll(l9, "-~", "-#"), strings.ReplaceAll(l10, "-~", "-#")
	i := strings.Index(l9, ".'~")
	if i < 0 {
		t.Fatal("fixture: no figures stretch")
	}
	lines := []string{"ZCZC SA38", "WYQQQOQRRU", l9, l10}
	fixed := append([]string(nil), lines...)
	fixed[2] = l9[:i] + sitor.Reverse(l9[i:])
	fixed[3] = sitor.Reverse(l10)
	if strings.ContainsAny(fixed[3], "#$!&;") {
		t.Errorf("the reversed line still holds marks: %q", fixed[3])
	}
	got, _ := DecodeChinese(fixed, 200)
	if !strings.Contains(got[3], "３９－５２．６３Ｎ／１１９－５０．２２Ｅ") {
		t.Errorf("the first position was not read from the reversed stretch: %q", got[3])
	}
	if n := strings.Count(got[3], Unreadable); n > 6 {
		t.Errorf("%d unreadable characters in the reversed line, want only the few that were lost in reception: %q", n, got[3])
	}
}
