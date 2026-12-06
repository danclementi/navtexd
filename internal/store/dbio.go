package store

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupDir = "backups"

// Backup is a saved copy of the message database (or of the message file of an earlier version).
type Backup struct {
	Name string    `json:"name"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

// Size is the size of the message database in bytes (including what is not yet moved from its journal into the main file).
func (s *Store) Size() int64 {
	var n int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(filepath.Join(s.dir, dbFile) + suffix); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// Backup copies the message database to backups/messages-<what>-<time>.db (a complete database, made while the program goes on
// working) and keeps only the newest keep copies made for that reason (keep <= 0: all). It returns the name of the copy.
func (s *Store) Backup(what string, keep int) (string, error) {
	return s.backup(what, keep)
}

func (s *Store) backup(what string, keep int) (string, error) {
	return s.backupWith(what, keep, func(full string) error { _, err := s.bdb.Exec(`VACUUM INTO ?`, full); return err })
}

// backupWith makes the copy with vacuum, which writes the database to the file it is given.
func (s *Store) backupWith(what string, keep int, vacuum func(full string) error) (string, error) {
	dir := filepath.Join(s.dir, backupDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("messages-%s-%s.db", what, time.Now().UTC().Format("20060102T150405Z"))
	full := filepath.Join(dir, name)
	os.Remove(full)
	if err := vacuum(full); err != nil {
		os.Remove(full)
		return "", err
	}
	if keep > 0 {
		all := s.backupFiles(what)
		sort.Strings(all) // the time is in the name
		for len(all) > keep {
			os.Remove(all[0])
			all = all[1:]
		}
	}
	return name, nil
}

// backupFiles lists the copies made for a reason, including those of earlier versions (.jsonl).
func (s *Store) backupFiles(what string) []string {
	var all []string
	for _, ext := range []string{"db", "jsonl"} {
		m, _ := filepath.Glob(filepath.Join(s.dir, backupDir, "messages-"+what+"-*."+ext))
		all = append(all, m...)
	}
	return all
}

// Backups lists the saved copies, newest first.
func (s *Store) Backups() []Backup {
	var all []string
	for _, ext := range []string{"db", "jsonl"} {
		m, _ := filepath.Glob(filepath.Join(s.dir, backupDir, "messages-*."+ext))
		all = append(all, m...)
	}
	out := []Backup{}
	for _, p := range all {
		if fi, err := os.Stat(p); err == nil {
			out = append(out, Backup{Name: filepath.Base(p), Size: fi.Size(), Time: fi.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out
}

// Export writes the records matching f (ignoring Limit and Offset) to w in the format of the message file of earlier versions
// (one JSON line each), oldest first. This text file can be imported again, and read by other programs.
func (s *Store) Export(w io.Writer, f Filter) (int, error) {
	f.Limit, f.Offset, f.Newest = 0, 0, false
	where, args := f.where(false)
	rows, err := s.rdb.Query(`SELECT b.data FROM records r JOIN bodies b ON b.id = r.id WHERE `+where+f.order(), args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	bw := bufio.NewWriter(w)
	n := 0
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return n, err
		}
		bw.WriteString(`{"op":"put","r":`)
		bw.WriteString(data)
		bw.WriteString("}\n")
		n++
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	return n, bw.Flush()
}

// recKey says whether two records are the same transmission (for merging).
func recKey(r *Record) string {
	return fmt.Sprintf("%d|%d|%s|%s", r.Received.UnixMilli(), r.Channel, r.Kind, r.Text())
}

// ImportResult says what an import did.
type ImportResult struct {
	Read     int    `json:"read"`     // records in the file
	Added    int    `json:"added"`    // records now in the log that were not before
	Skipped  int    `json:"skipped"`  // merge: records that were already there
	Replaced int    `json:"replaced"` // replace: records that were in the log before
	Backup   string `json:"backup"`   // the copy of the old log
}

// Import reads a message file (or an export) from r. With replace the log becomes exactly the file's records (the old log is
// saved to the backups folder first); otherwise records that are not already in the log (same time, channel, kind and text) are
// added with new numbers. A file without any record is refused and nothing changes.
func (s *Store) Import(r io.Reader, replace bool) (ImportResult, error) {
	return s.ImportWith(r, replace, nil)
}

// ImportWith is Import where place (when not nil) is applied to every record first: it can give a record made with another
// station table its station's place and key in this one.
func (s *Store) ImportWith(r io.Reader, replace bool, place func(*Record)) (ImportResult, error) {
	in := map[int64]*Record{}
	var order []int64
	bad := 0
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var o struct {
			Op string  `json:"op"`
			R  *Record `json:"r,omitempty"`
			ID int64   `json:"id,omitempty"`
		}
		if json.Unmarshal([]byte(line), &o) != nil || (o.Op != "put" && o.Op != "del") {
			bad++
			continue
		}
		switch {
		case o.Op == "put" && o.R != nil && o.R.ID > 0 && !o.R.Received.IsZero():
			if _, seen := in[o.R.ID]; !seen {
				order = append(order, o.R.ID)
			}
			in[o.R.ID] = o.R
		case o.Op == "del":
			delete(in, o.ID)
		default:
			bad++
		}
	}
	if err := sc.Err(); err != nil {
		return ImportResult{}, err
	}
	recs := make([]*Record, 0, len(in))
	for _, id := range order {
		if r, ok := in[id]; ok {
			recs = append(recs, r)
		}
	}
	if len(recs) == 0 {
		return ImportResult{}, errors.New("the file has no log records (is it a messages.jsonl or an export from this program?)")
	}
	if bad > len(recs) {
		return ImportResult{}, fmt.Errorf("the file does not look like a log: %d unreadable lines", bad)
	}
	if place != nil {
		for _, r := range recs {
			place(r)
		}
	}
	return s.ImportRecords(recs, replace)
}

// ImportRecords puts records made elsewhere (read from a file by Import, or converted from the log of another program) in the
// log: with replace the log becomes exactly these records (the old log is saved to the backups folder first; the records keep
// their numbers when these are all different and none was used by the log before, else they get new numbers in the order given), otherwise records that are not
// already in the log (same time, channel, kind and text) are added with new numbers.
func (s *Store) ImportRecords(recs []*Record, replace bool) (ImportResult, error) {
	if len(recs) == 0 {
		return ImportResult{}, errors.New("no records to import")
	}
	seen := map[int64]bool{}
	renumber := false
	for _, r := range recs {
		normalize(r)
		if r.Station == "" {
			r.Station = "UNID"
		}
		if r.ID <= 0 || seen[r.ID] {
			renumber = true
		}
		seen[r.ID] = true
	}
	if renumber {
		for i, r := range recs {
			r.ID = int64(i + 1)
		}
	}
	res := ImportResult{Read: len(recs)}
	if replace {
		// The backup and the replacement are made on the one write connection (see openDB), taken first: records stored
		// meanwhile (by the Runner's record queue, never the decoding itself) wait until the replacement is done, so the backup holds every record that is deleted below
		// and nothing is stored between the backup and the delete.
		ctx := context.Background()
		conn, err := s.wdb.Conn(ctx)
		if err != nil {
			return res, err
		}
		defer conn.Close()
		name, err := s.backupWith("before-import", 0, func(full string) error {
			_, err := conn.ExecContext(ctx, `VACUUM INTO ?`, full)
			return err
		})
		if err != nil {
			return res, fmt.Errorf("could not save the current log first: %w", err)
		}
		res.Backup = name
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return res, err
		}
		defer tx.Rollback()
		var old int
		tx.QueryRow(`SELECT count(*) FROM records WHERE deleted_at IS NULL`).Scan(&old)
		res.Replaced = old
		for _, q := range []string{`DELETE FROM records`, `DELETE FROM bodies`, `DELETE FROM batches`, `DELETE FROM edit_history`} {
			if _, err := tx.Exec(q); err != nil {
				return res, err
			}
		}
		// A number the log has used before (they are never reused) must not come back for another record: a client that
		// still shows the old log could otherwise find one of its records under that number, with a version that fits.
		// So the records keep their numbers only when all of them are new; else they are numbered from the next free one.
		next, err := nextID(tx)
		if err != nil {
			return res, err
		}
		fresh := true
		for _, r := range recs {
			fresh = fresh && r.ID >= next
		}
		for i, r := range recs {
			if !fresh {
				r.ID = next + int64(i)
			}
			r.Version = 1
			if err := insertRec(tx, r); err != nil {
				return res, err
			}
		}
		if err := tx.Commit(); err != nil {
			return res, err
		}
		res.Added = len(recs)
		s.live.Store(int64(len(recs)))
		return res, nil
	}
	tx, err := s.wdb.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	have := map[string]bool{}
	rows, err := tx.Query(`SELECT r.received, r.channel, r.kind, b.text FROM records r JOIN bodies b ON b.id = r.id WHERE r.deleted_at IS NULL`)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var rx, kind, text string
		var ch int
		if rows.Scan(&rx, &ch, &kind, &text) == nil {
			have[fmt.Sprintf("%d|%d|%s|%s", parseTS(rx).UnixMilli(), ch, kind, text)] = true
		}
	}
	rows.Close()
	next, err := nextID(tx)
	if err != nil {
		return res, err
	}
	for _, r := range recs {
		k := recKey(r)
		if have[k] {
			res.Skipped++
			continue
		}
		have[k] = true
		r.ID, r.Version = next, 1
		next++
		if err := insertRec(tx, r); err != nil {
			return res, err
		}
		res.Added++
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	s.live.Add(int64(res.Added))
	return res, nil
}
