// Package catalog owns the station table (kept as a YaND-format file in the data directory), identifies the stations of
// received records and supports editing keywords, import, export and re-identification.
package catalog

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"navtex/internal/gbcode"
	"navtex/internal/geo"
	"navtex/internal/ident"
	"navtex/internal/stations"
	"navtex/internal/store"
)

//go:embed default_stations.txt
var baseTable []byte

// The addendum holds stations that the community's table lacks, or that this program corrects. It is merged over the base table
// when the program starts: a station with the same frequency, NAVAREA, ID letter and call sign takes the place of the base row,
// the others are added at the end. Edit navtexd_station_addendum.txt and build again.
//
//go:embed navtexd_station_addendum.txt
var addendumTable []byte

// chineseHz is the carrier of the national NAVTEX service of China, whose text is Chinese (GB 2312, see package gbcode).
const chineseHz = 486000

// FileName is the station table inside the data directory.
const FileName = "navtexd_stations.txt"

// LegacyFileName is the name that versions before v0.10 used. A file with this name is moved to FileName at the first start,
// and kept as LegacyOldName.
const (
	LegacyFileName = "YAND_STATIONS.txt"
	LegacyOldName  = "YAND_STATIONS.old"
)

var (
	defaultOnce  sync.Once
	defaultBytes []byte
)

// defaultTable is the table shipped with the program: the base table with the addendum merged over it.
func defaultTable() []byte {
	defaultOnce.Do(func() { defaultBytes = MergeTables(baseTable, addendumTable) })
	return defaultBytes
}

// rowKey identifies a station row of a table file by frequency, NAVAREA, ID letter and call sign ("" for a line that is not a row).
func rowKey(line string) string {
	f := strings.SplitN(line, "#", 5)
	if len(f) < 5 {
		return ""
	}
	freq := strings.TrimSpace(f[1])
	if v, err := strconv.ParseFloat(freq, 64); err == nil {
		freq = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return strings.TrimSpace(f[0]) + "#" + freq + "#" + strings.ToUpper(strings.TrimSpace(f[2])) + "#" + strings.ToUpper(strings.TrimSpace(f[3]))
}

// MergeTables puts the rows of add over a table: a row with the key of a row of base replaces it where it is, any other row is
// added at the end. The header line and the line ends (CRLF) of base are kept.
func MergeTables(base, add []byte) []byte {
	lines := func(b []byte) []string {
		s := strings.ReplaceAll(string(b), "\r\n", "\n")
		out := strings.Split(strings.TrimRight(s, "\n"), "\n")
		return out
	}
	bl, al := lines(base), lines(add)
	at := map[string]int{}
	for i, l := range bl {
		if k := rowKey(l); k != "" {
			at[k] = i
		}
	}
	for _, l := range al {
		k := rowKey(l)
		if k == "" {
			continue // the header
		}
		if i, ok := at[k]; ok {
			bl[i] = l
		} else {
			at[k] = len(bl)
			bl = append(bl, l)
		}
	}
	return []byte(strings.Join(bl, "\r\n") + "\r\n")
}

// Catalog is the station table and identifier.
type Catalog struct {
	mu       sync.RWMutex
	path     string // navtexd_stations.txt: the effective table, written by the program
	userPath string // navtexd_user.json: the operator's changes to the shipped table
	ov       Overlay
	tab      *stations.Table // every shipped station (a deleted one too), then the operator's own
	dead     []bool          // shipped stations that the operator deleted: in the list, not used
	own      []bool          // the operator's own stations
	id       *ident.Identifier
	st       *store.Store

	gloss     map[string]string // English meanings of keywords (see gloss.go)
	glossPath string

	disabled map[string]bool // stations (by key) whose messages are not logged
	prio     map[string]bool // stations (by key) on the priority list of the Timeline tab (priority.go)

	keys  []string                       // the key of every station of the table (see StationKeys)
	index atomic.Pointer[map[string]int] // key -> the station's place in the table (1-based); read without a lock by the store
	warns []string                       // what is odd about the table (stations that cannot be told apart)

	// Notice says what Open did to the station file of an earlier version (empty when nothing).
	Notice string

	// Position returns the operator's position (ok false when not set).
	Position func() (lat, lon float64, ok bool)
}

// Open makes the station table from the table shipped with the program and the operator's changes to it (navtexd_user.json, see
// overlay.go), and writes it to <dir>/navtexd_stations.txt. A station file that was not written with the overlay (the file of a
// version that had no overlay, a YAND_STATIONS.txt of an earlier version, or a file changed from outside) is read as the operator's
// version of the table: it is saved in the backups folder, and what it has that the shipped table lacks, or lacks that the shipped
// table has, becomes the overlay.
func Open(dir string, st *store.Store) (*Catalog, error) {
	c := &Catalog{path: filepath.Join(dir, FileName), userPath: filepath.Join(dir, UserFileName), st: st}
	ov, haveOv, err := readOverlay(c.userPath)
	if err != nil {
		return nil, err
	}
	if err := c.loadGloss(dir); err != nil {
		return nil, err
	}
	fileBytes, ferr := os.ReadFile(c.path)
	if ferr != nil && !errors.Is(ferr, os.ErrNotExist) {
		return nil, ferr
	}
	var user []byte // the operator's version of the table, when the file is not the one this program wrote
	legacy := filepath.Join(dir, LegacyFileName)
	fromLegacy := false
	switch {
	case ferr == nil && haveOv && ov.FileSHA == sumOf(fileBytes):
	case ferr == nil:
		user = fileBytes
	default:
		if old, err := os.ReadFile(legacy); err == nil {
			user, fromLegacy = old, true
		}
	}
	if user != nil {
		tab, err := stations.Parse(bytes.NewReader(user))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.path, err)
		}
		if len(tab.Stations) == 0 {
			return nil, fmt.Errorf("%s: the file contains no stations", c.path)
		}
		if ferr == nil {
			if name, err := c.backupLocked(); err != nil {
				return nil, fmt.Errorf("could not save the station file first: %w", err)
			} else if name != "" {
				c.Notice = "backups/" + name
			}
		}
		first := !haveOv
		var notes []string
		ov, notes = derive(tab, first, ov)
		defer func() {
			if len(notes) > 0 {
				c.Notice += " Left out: " + strings.Join(notes, "; ") + "."
			}
		}()
		switch {
		case fromLegacy:
			c.Notice = "The station table " + LegacyFileName + " is now " + FileName + " (a copy of it): the shipped table with your changes (" + UserFileName + ")."
		case first:
			c.Notice = fmt.Sprintf("The station table is now the table shipped with the program and your changes to it, which are kept in %s (%s). The file %s is written from them; the one you had is saved as %s.",
				UserFileName, ov.summary(), FileName, c.Notice)
		default:
			c.Notice = fmt.Sprintf("The station file was changed from outside; your changes to the shipped table are now %s. The previous file is saved as %s.", ov.summary(), c.Notice)
		}
	}
	ov, rekeyed := fixKeys(ov)
	c.ov = ov
	c.set(build(ov))
	if err := c.save(); err != nil {
		return nil, err
	}
	if len(rekeyed) > 0 {
		c.Notice += " After the release: " + strings.Join(rekeyed, "; ") + "."
	}
	if fromLegacy {
		keep := filepath.Join(dir, LegacyOldName)
		for i := 2; ; i++ {
			if _, err := os.Stat(keep); errors.Is(err, os.ErrNotExist) {
				break
			}
			keep = filepath.Join(dir, fmt.Sprintf("YAND_STATIONS-%d.old", i))
		}
		if err := os.Rename(legacy, keep); err != nil {
			c.Notice += " (The old file " + LegacyFileName + " could not be renamed: " + err.Error() + ".)"
		} else {
			c.Notice += " The old file was renamed " + filepath.Base(keep) + "."
		}
	}
	c.loadLogging()
	c.loadPriority()
	if st != nil {
		st.SetResolver(c.resolve)
		if _, err := st.BackfillStationKeys(c.keyFor); err != nil {
			return nil, err
		}
		if _, err := st.ResyncStations(c.resolve); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// summary says in words what the overlay holds.
func (o Overlay) summary() string {
	var add, del int
	for _, e := range o.Stations {
		add += len(e.AddGID) + len(e.AddUID)
		del += len(e.DelGID) + len(e.DelUID)
	}
	return fmt.Sprintf("%d keywords added, %d shipped keywords removed, %d stations of your own, %d shipped stations removed", add, del, len(o.Extra), len(o.Hidden))
}

// LoggingFile holds the selective-logging choice in the data directory.
const LoggingFile = "selective_logging.json"

// key identifies a station across table updates.
func key(s stations.Station) string {
	return fmt.Sprintf("%s#%d#%s#%s", stations.FreqString(s.FreqKHz), s.NavArea, s.ID, s.Callsign)
}

func (c *Catalog) loggingPath() string { return filepath.Join(filepath.Dir(c.path), LoggingFile) }

func (c *Catalog) loadLogging() {
	c.disabled = map[string]bool{}
	var f struct {
		Disabled []string `json:"disabled"`
	}
	if b, err := os.ReadFile(c.loggingPath()); err == nil && json.Unmarshal(b, &f) == nil {
		for _, k := range f.Disabled {
			c.disabled[k] = true
		}
	}
}

// logKey names a station in the selective-logging file: the key of a shipped station, "U#" and that for the operator's own.
func (c *Catalog) logKey(i int) string {
	if c.own[i] {
		return "U#" + key(c.tab.Stations[i])
	}
	return key(c.tab.Stations[i])
}

// Logged reports whether messages of the station (ID, 0 = unidentified) are to be stored.
func (c *Catalog) Logged(id int) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if id < 1 || id > len(c.tab.Stations) {
		return true
	}
	return !c.disabled[c.logKey(id-1)]
}

// Disabled returns the IDs of the stations that are not logged.
func (c *Catalog) Disabled() []int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := []int{}
	for i := range c.tab.Stations {
		if c.disabled[c.logKey(i)] && !c.dead[i] {
			out = append(out, i+1)
		}
	}
	return out
}

// SetDisabled chooses the stations that are not logged (by ID). Choices for stations that are not in the current table
// are kept.
func (c *Catalog) SetDisabled(ids []int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	inTable := map[string]bool{}
	for i := range c.tab.Stations {
		inTable[c.logKey(i)] = true
	}
	next := map[string]bool{}
	for k := range c.disabled {
		if !inTable[k] {
			next[k] = true
		}
	}
	for _, id := range ids {
		if id >= 1 && id <= len(c.tab.Stations) {
			next[c.logKey(id-1)] = true
		}
	}
	keys := make([]string, 0, len(next))
	for k := range next {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b, _ := json.MarshalIndent(map[string]any{"disabled": keys}, "", "  ")
	if err := os.WriteFile(c.loggingPath(), b, 0o644); err != nil {
		return err
	}
	c.disabled = next
	return nil
}

func (c *Catalog) set(b built) {
	c.tab, c.dead, c.own, c.keys = b.tab, b.dead, b.own, b.keys
	c.id = ident.NewActive(b.tab, b.dead)
	_, c.warns = StationKeys(b.tab.Stations)
	idx := make(map[string]int, len(c.keys))
	for i, k := range c.keys {
		idx[k] = i + 1
	}
	c.index.Store(&idx)
}

// StationKeys gives every station of a table its key: what the station is, whatever its place in the table. A record stores
// the key, so that rows can be moved, added or removed (in a spreadsheet, say) without the log pointing at the wrong
// station. The key is frequency, NAVAREA, B1 letter and call sign. Stations that would share a key (two rows with the call
// sign "___", say) are told apart by their names, and then by their order; the second result says which.
func StationKeys(list []stations.Station) (keys, warnings []string) {
	count := map[string]int{}
	for _, s := range list {
		count[key(s)]++
	}
	used := map[string]bool{}
	for i, s := range list {
		k := key(s)
		if count[k] > 1 {
			k += "#" + strings.TrimSpace(s.Name)
		}
		if used[k] {
			for n := 2; ; n++ {
				if k2 := fmt.Sprintf("%s#%d", k, n); !used[k2] {
					warnings = append(warnings, fmt.Sprintf("station %d (%s %s) cannot be told apart from an earlier station: change its call sign or name", i+1, key(s), s.Name))
					k = k2
					break
				}
			}
		}
		used[k] = true
		keys = append(keys, k)
	}
	return keys, warnings
}

// resolve gives the place (1-based) in the table of the station with the given key.
func (c *Catalog) resolve(k string) (int, bool) {
	p := c.index.Load()
	if p == nil {
		return 0, false
	}
	id, ok := (*p)[k]
	return id, ok
}

// keyOf gives the key of the station at the given place (1-based; "" when there is none).
func (c *Catalog) keyOf(id int) string {
	if id < 1 || id > len(c.keys) {
		return ""
	}
	return c.keys[id-1]
}

// keyFor gives the key of the station a record of an earlier version names by its place: the station at that place if its
// label (when given) and channel agree, else the station of the table with that label on the channel ("" when there is none).
func (c *Catalog) keyFor(id int, label string, channel int) string {
	if id >= 1 && id <= len(c.tab.Stations) {
		if s := c.tab.Stations[id-1]; s.Hz() == channel && (label == "" || Label(s) == label) {
			return c.keys[id-1]
		}
	}
	if label == "" {
		return ""
	}
	for i, s := range c.tab.Stations {
		if s.Hz() == channel && Label(s) == label {
			return c.keys[i]
		}
	}
	return ""
}

// Warnings lists what is odd about the table (stations that cannot be told apart).
func (c *Catalog) Warnings() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]string(nil), c.warns...)
}

// Resync brings the records' places in the table in line with their stations' keys (after an import, say).
func (c *Catalog) Resync() (int, error) { return c.resync() }

// resync brings the records' places in line with the table (call it after the table changed, without holding c.mu).
func (c *Catalog) resync() (int, error) {
	if c.st == nil {
		return 0, nil
	}
	return c.st.ResyncStations(c.resolve)
}

// Label is the station text shown in the Log: "GNI Niton,ENG" (call sign, name, country code).
func Label(s stations.Station) string {
	cs := s.Callsign
	if cs == "___" {
		cs = ""
	}
	return strings.TrimSpace(cs+" "+s.Name) + "," + s.CountryCode
}

// Station returns the station with the given ID (1-based; 0 is "unidentified").
func (c *Catalog) Station(id int) (stations.Station, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if id < 1 || id > len(c.tab.Stations) {
		return stations.Station{}, false
	}
	return c.tab.Stations[id-1], true
}

// Stations returns a copy of the table.
func (c *Catalog) Stations() (version string, list []stations.Station) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.tab.Version, append([]stations.Station(nil), c.tab.Stations...)
}

// textAndFreq returns the text that the keywords are looked for in, and the frequency (kHz) that the candidates are taken from.
// The text is the received lines without ZCZC and NNNN. The national service of China sends GB 2312 characters as letters:
// the keywords are Chinese, so they are looked for in the characters (the station is identified before the text is corrected,
// so the text is read here). Only a message received on 486 kHz is read that way; no other channel is tested for it.
func textAndFreq(r *store.Record) (string, float64) {
	var lines []string
	for i, l := range r.Lines {
		if strings.HasPrefix(l.Text, "ZCZC") || l.Text == "NNNN" || i == 0 && r.StartFix != "" {
			continue
		}
		lines = append(lines, l.Text)
	}
	khz := float64(r.Channel) / 1000
	if r.Channel == chineseHz {
		if dec, ok := gbcode.DecodeChinese(lines, 200); ok {
			lines = dec
		}
	}
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(l)
		sb.WriteByte('\n')
	}
	return sb.String(), khz
}

// Enrich identifies the station of r and sets its station, area, distance and identification fields. A record the
// operator has edited (Manual) keeps its B1 and NAVAREA, and only the station is looked up for them.
func (c *Catalog) Enrich(r *store.Record) {
	counts := map[int]int(nil)
	if c.st != nil {
		counts = c.st.CountByStation()
	}
	c.mu.Lock() // the identifier's History hook is shared
	defer c.mu.Unlock()
	r.Station, r.StationID, r.DistanceKm, r.BearingDeg, r.IdentMethod, r.IdentScore, r.Candidates = "UNID", 0, 0, 0, "", 0, nil
	r.StationKey, r.PickedKey = "", c.keyOf(r.Picked)
	if r.Picked < 0 {
		r.PickedKey = store.PickedNone
	}
	place := func(s stations.Station, idx int, method string, score float64) {
		r.Station, r.StationID, r.IdentMethod, r.IdentScore = Label(s), idx+1, method, store.F2(score)
		r.StationKey = c.keyOf(idx + 1)
		if r.NavArea == 0 || !r.Manual {
			r.NavArea = s.NavArea
		}
		if lat, lon, ok := c.opPos(); ok {
			r.DistanceKm = math.Round(geo.DistanceKm(lat, lon, s.Lat, s.Lon))
			r.BearingDeg = math.Round(geo.BearingDeg(lat, lon, s.Lat, s.Lon))
		}
	}
	if r.Kind == "fragment" {
		// only the operator can give a fragment a station: a "forced ID"
		if r.Picked >= 1 && r.Picked <= len(c.tab.Stations) && !c.dead[r.Picked-1] && c.tab.Stations[r.Picked-1].Hz() == r.Channel {
			place(c.tab.Stations[r.Picked-1], r.Picked-1, "forced ID", 0)
		}
		return
	}
	text, khz := textAndFreq(r)
	in := ident.Input{FreqKHz: khz, B1: r.B1, When: r.Received, Text: text}
	if r.Manual {
		in.NavArea = r.NavArea
	}
	if c.Position != nil {
		in.OpLat, in.OpLon, in.HaveOp = c.Position()
	}
	c.id.History = func(i int) int { return counts[i+1] }
	res := c.id.Identify(in)
	for _, cd := range res.Candidates {
		r.Candidates = append(r.Candidates, store.Candidate{StationID: cd.Index + 1, Key: c.keyOf(cd.Index + 1), Label: Label(c.tab.Stations[cd.Index]), Score: store.F2(cd.Score)})
	}
	if r.Picked < 0 {
		return // kept unidentified by the operator (the candidates stay, for Why?)
	}
	if r.Picked >= 1 && r.Picked <= len(c.tab.Stations) && !c.dead[r.Picked-1] && c.tab.Stations[r.Picked-1].Hz() == r.Channel {
		// the operator chose this station among the candidates (needed when several share frequency, B1 and NAVAREA)
		res.Index, res.Method, res.Score = r.Picked-1, "forced ID", 0 // not among the candidates: a forced ID
		for _, cd := range res.Candidates {
			if cd.Index == res.Index {
				res.Method, res.Score = "manual", cd.Score
			}
		}
	}
	if res.Index < 0 {
		return
	}
	place(c.tab.Stations[res.Index], res.Index, res.Method, res.Score)
}

// Placer returns a function that gives a record made by another program (the log of YaND) its place in this station table: when
// the record's station label and frequency are those of a station of the table, the station's number, its NAVAREA when the record
// has none, and the distance and bearing from the operator's position are set. Other records stay as they are.
func (c *Catalog) Placer() func(r *store.Record) {
	c.mu.RLock()
	byLabel := map[string]int{}
	for i, s := range c.tab.Stations {
		if !c.dead[i] {
			byLabel[fmt.Sprintf("%d|%s", s.Hz(), Label(s))] = i
		}
	}
	list := c.tab.Stations
	keys := append([]string(nil), c.keys...)
	c.mu.RUnlock()
	lat, lon, haveOp := c.opPos()
	return func(r *store.Record) {
		i, ok := byLabel[fmt.Sprintf("%d|%s", r.Channel, r.Station)]
		if !ok {
			if r.StationKey == "" {
				r.StationID = 0 // (a place in the table of another program or version means nothing here)
			}
			return
		}
		s := list[i]
		r.StationID, r.StationKey = i+1, keys[i]
		if r.NavArea == 0 {
			r.NavArea = s.NavArea
		}
		if haveOp {
			r.DistanceKm = math.Round(geo.DistanceKm(lat, lon, s.Lat, s.Lon))
			r.BearingDeg = math.Round(geo.BearingDeg(lat, lon, s.Lat, s.Lon))
		}
	}
}

func (c *Catalog) opPos() (lat, lon float64, ok bool) {
	if c.Position == nil {
		return 0, 0, false
	}
	return c.Position()
}

// save writes the effective table (navtexd_stations.txt) and the overlay, which records the checksum of that file.
func (c *Catalog) save() error {
	var b bytes.Buffer
	if err := c.activeTable().Write(&b); err != nil {
		return err
	}
	c.ov.FileSHA = sumOf(b.Bytes())
	if old, err := os.ReadFile(c.path); err != nil || !bytes.Equal(old, b.Bytes()) {
		if err := os.WriteFile(c.path+".tmp", b.Bytes(), 0o644); err != nil {
			return err
		}
		if err := os.Rename(c.path+".tmp", c.path); err != nil {
			return err
		}
	}
	return writeOverlay(c.userPath, c.ov)
}

// adopt makes the given table (the stations in use, as a station file has them) the effective one: what differs from the shipped
// table becomes the overlay. A shipped station that the table lacks is taken as deleted by the operator. The second result lists
// what was left out (fields of shipped stations, stations in conflict).
func (c *Catalog) adopt(t *stations.Table) ([]string, error) {
	ov, notes := derive(t, false, c.ov)
	return notes, c.commit(ov)
}

// SetKeywords replaces one keyword list (kind "GID" or "UID") of a station. Blank entries and repeats are dropped; the
// length of a list is not limited.
func (c *Catalog) SetKeywords(id int, kind string, list []string) error {
	kind = strings.ToUpper(kind)
	if kind != "GID" && kind != "UID" {
		return fmt.Errorf("keyword type %q: want GID or UID", kind)
	}
	var clean []string
	seen := map[string]bool{}
	for _, k := range list {
		k = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(k, "#", ""), ",", ""))
		if strings.TrimSpace(k) == "" || seen[k] {
			continue
		}
		seen[k] = true
		clean = append(clean, k)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if id < 1 || id > len(c.tab.Stations) {
		return fmt.Errorf("no station %d", id)
	}
	return c.setKeywordsLocked(id, kind, clean)
}

// RevertKeywords gives a station its shipped keyword list again (kind "GID" or "UID"): the operator's additions to it go, and the
// shipped keywords that were removed come back. A station of the operator's own has no shipped list: its list is left as it is.
func (c *Catalog) RevertKeywords(id int, kind string) error {
	kind = strings.ToUpper(kind)
	if kind != "GID" && kind != "UID" {
		return fmt.Errorf("keyword type %q: want GID or UID", kind)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if id < 1 || id > len(c.tab.Stations) {
		return fmt.Errorf("no station %d", id)
	}
	if c.own[id-1] || c.dead[id-1] {
		return errors.New("only a shipped station that is in use has a shipped list to go back to")
	}
	gid, uid, ok := shippedLists(c.keys[id-1])
	if !ok {
		return errors.New("that station is not in the table shipped with the program")
	}
	if kind == "GID" {
		return c.setKeywordsLocked(id, kind, append([]string(nil), gid...))
	}
	return c.setKeywordsLocked(id, kind, append([]string(nil), uid...))
}

// Origins says, for every station of the table (in its order), what of it is the operator's.
func (c *Catalog) Origins() []Origin {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return origins(c.ov)
}

// Export returns the table in the YaND file format.
func (c *Catalog) Export() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var b bytes.Buffer
	c.activeTable().Write(&b)
	return b.Bytes()
}

// Import makes the table equal to one read from data in the YaND file format: shipped stations that the file lacks are deleted (they
// stay in the list, struck through), a shipped station's keyword lists are the file's, and stations that the table does not ship
// are the operator's own (the ones in conflict with a station in use are skipped). It returns the number of stations in use, the name
// of the backup of the table as it was, and what was left out.
func (c *Catalog) Import(data []byte) (n int, backup string, notes []string, err error) {
	tab, err := stations.Parse(bytes.NewReader(data))
	if err != nil {
		return 0, "", nil, err
	}
	if len(tab.Stations) == 0 {
		return 0, "", nil, errors.New("the file contains no stations")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if backup, err = c.backupLocked(); err != nil {
		return 0, "", nil, fmt.Errorf("could not save the current table first: %w", err)
	}
	if notes, err = c.adopt(tab); err != nil {
		return 0, backup, notes, err
	}
	_, err = c.resync() // (records follow their stations to their new places)
	return len(c.activeTable().Stations), backup, notes, err
}

// MergeResult says what a merge import did.
type MergeResult struct {
	Stations int      // stations in use now
	Added    int      // stations of the file that the table lacked (now the operator's own)
	Changed  int      // stations of the table that the file changed (new keywords)
	Keywords int      // keywords added to existing stations
	Backup   string   // the table as it was, saved first (empty when nothing changes)
	Notes    []string // what was left out
}

// ImportMerge merges the stations of a file into the table; it never deletes anything. A station that the table has in use gets
// the keywords of the file's row that it lacks (its own stay, in their order); the file's other fields are ignored. A station that
// the table lacks (same frequency, NAVAREA, ID letter and call sign) becomes one of the operator's own, unless it is in conflict with
// a station in use; a deleted shipped station stays deleted. The table is saved first (backups folder) when anything changes.
func (c *Catalog) ImportMerge(data []byte) (MergeResult, error) {
	var res MergeResult
	imp, err := stations.Parse(bytes.NewReader(data))
	if err != nil {
		return res, err
	}
	if len(imp.Stations) == 0 {
		return res, errors.New("the file contains no stations")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	act := c.activeTable()
	have := map[string]int{}
	ak, _ := StationKeys(act.Stations)
	for i, k := range ak {
		have[k] = i
	}
	deadKey := map[string]bool{}
	for i, d := range c.dead {
		if d {
			deadKey[c.keys[i]] = true
		}
	}
	impKeys, _ := StationKeys(imp.Stations)
	merged := make([]stations.Station, len(act.Stations))
	copy(merged, act.Stations)
	union := func(mine, theirs []string) ([]string, int) {
		out := append([]string(nil), mine...)
		added := 0
	next:
		for _, k := range theirs {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			for _, m := range out {
				if strings.EqualFold(strings.TrimSpace(m), k) {
					continue next
				}
			}
			out = append(out, k)
			added++
		}
		return out, added
	}
	for n, st := range imp.Stations {
		i, ok := have[impKeys[n]]
		switch {
		case !ok && deadKey[impKeys[n]]:
		case !ok:
			have[impKeys[n]] = len(merged)
			merged = append(merged, st)
			res.Added++
		default:
			g, ga := union(merged[i].GID, st.GID)
			u, ua := union(merged[i].UID, st.UID)
			if ga+ua > 0 {
				merged[i].GID, merged[i].UID = g, u
				res.Keywords += ga + ua
				res.Changed++
			}
		}
	}
	res.Stations = len(merged)
	if res.Added == 0 && res.Changed == 0 {
		return res, nil
	}
	if res.Backup, err = c.backupLocked(); err != nil {
		return res, fmt.Errorf("could not save the current table first: %w", err)
	}
	ov, notes := derive(&stations.Table{Version: act.Version, Stations: merged}, false, c.ov)
	res.Notes = notes
	res.Added -= len(notes)
	if err = c.commit(ov); err != nil {
		return res, err
	}
	res.Stations = len(c.activeTable().Stations)
	_, err = c.resync()
	return res, err
}

// backupLocked copies the table file to backups/navtexd_stations-<time it was last saved>.txt and returns that name (empty when
// there is no file yet).
func (c *Catalog) backupLocked() (string, error) {
	fi, err := os.Stat(c.path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(c.path), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := "navtexd_stations-" + fi.ModTime().UTC().Format("20060102T150405Z") + ".txt"
	for i := 2; ; i++ { // two imports in the same second: keep both
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("navtexd_stations-%s-%d.txt", fi.ModTime().UTC().Format("20060102T150405Z"), i)
	}
	return name, os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func sameCandidates(a, b []store.Candidate) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Reidentify runs the identification again over the stored records (after a table or position change). It returns how
// many records changed.
func (c *Catalog) Reidentify(st *store.Store) (int, error) {
	recs, _ := st.Query(store.Filter{})
	changed := 0
	for _, r := range recs {
		old := r
		c.Enrich(&r)
		if r.StationID == old.StationID && r.NavArea == old.NavArea && r.DistanceKm == old.DistanceKm && r.BearingDeg == old.BearingDeg &&
			r.IdentMethod == old.IdentMethod && r.IdentScore == old.IdentScore && sameCandidates(r.Candidates, old.Candidates) {
			continue
		}
		if _, err := st.Update(r); err != nil && !errors.Is(err, store.ErrConflict) && !errors.Is(err, store.ErrNotFound) {
			return changed, err
		}
		changed++
	}
	return changed, nil
}
