package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Cutting a record in two (SERVER_DESIGN §63): the parts replace the record as one action on the Undo stack (a batch of
// kind "cut"). The record leaves the table (it is kept whole in edit_history, so it is not in the trash either) and the parts
// are added with new numbers; edit_history has a row with empty data for each part. Undo removes the parts and puts the
// record back with its own number.

// Cut replaces record id (which must be at version ver) with parts, which get new numbers; it returns them as stored.
func (s *Store) Cut(id int64, ver int, parts []Record, desc string) ([]Record, error) {
	if len(parts) < 2 {
		return nil, errors.New("a cut needs two parts")
	}
	tx, err := s.wdb.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var cur int
	var old string
	err = tx.QueryRow(`SELECT r.version, b.data FROM records r JOIN bodies b ON b.id = r.id WHERE r.id=? AND r.deleted_at IS NULL`, id).Scan(&cur, &old)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if cur != ver {
		return nil, ErrConflict
	}
	res, err := tx.Exec(`INSERT INTO batches(at, kind, descr) VALUES (?, 'cut', ?)`, ts(time.Now()), desc)
	if err != nil {
		return nil, err
	}
	bid, _ := res.LastInsertId()
	if _, err := tx.Exec(`INSERT INTO edit_history(batch_id, rec_id, data) VALUES (?, ?, ?)`, bid, id, old); err != nil {
		return nil, err
	}
	for _, q := range []string{`DELETE FROM bodies WHERE id=?`, `DELETE FROM records WHERE id=?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return nil, err
		}
	}
	out := make([]Record, len(parts))
	for i, p := range parts {
		if p.ID, err = nextID(tx); err != nil {
			return nil, err
		}
		p.Version = 1
		normalize(&p)
		if p.Station == "" {
			p.Station = "UNID"
		}
		if err := insertRec(tx, &p); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`INSERT INTO edit_history(batch_id, rec_id, data) VALUES (?, ?, '')`, bid, p.ID); err != nil {
			return nil, err
		}
		out[i] = p
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.live.Add(int64(len(parts) - 1))
	return out, nil
}

// undoCut takes back cut batch bid inside tx: the parts go (wherever they are, in the log or the trash) and the record
// comes back. It returns the record and the numbers of the parts, and how the count of records in the log changes.
func (s *Store) undoCut(tx *sql.Tx, bid int64) (Record, []int64, int, error) {
	rows, err := tx.Query(`SELECT rec_id, data FROM edit_history WHERE batch_id=? ORDER BY rowid`, bid)
	if err != nil {
		return Record{}, nil, 0, err
	}
	var orig string
	var parts []int64
	for rows.Next() {
		var id int64
		var data string
		if err := rows.Scan(&id, &data); err != nil {
			rows.Close()
			return Record{}, nil, 0, err
		}
		if data == "" {
			parts = append(parts, id)
		} else {
			orig = data
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Record{}, nil, 0, err
	}
	r, err := s.decode(orig)
	if err != nil {
		return Record{}, nil, 0, err
	}
	gained := 0
	for _, id := range parts {
		var del sql.NullString
		if err := tx.QueryRow(`SELECT deleted_at FROM records WHERE id=?`, id).Scan(&del); err == nil && !del.Valid {
			gained--
		}
		for _, q := range []string{`DELETE FROM bodies WHERE id=?`, `DELETE FROM records WHERE id=?`, `DELETE FROM edit_history WHERE rec_id=? AND batch_id<>?`} {
			args := []any{id}
			if strings.HasSuffix(q, "<>?") {
				args = append(args, bid)
			}
			if _, err := tx.Exec(q, args...); err != nil {
				return Record{}, nil, 0, err
			}
		}
	}
	r.Version++ // clients that kept the old copy refetch it
	if err := insertRec(tx, &r); err != nil {
		return Record{}, nil, 0, err
	}
	gained++
	if _, err := tx.Exec(`DELETE FROM edit_history WHERE batch_id=?`, bid); err != nil {
		return Record{}, nil, 0, err
	}
	return r, parts, gained, nil
}
