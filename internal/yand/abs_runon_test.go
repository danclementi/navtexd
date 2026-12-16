package yand

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
)

// TestReadABSRunOn: real log tables keep 34 records to a block, from data offset 386, so the last three of a block run on into
// the first 342 data bytes of the next page. That page may be another page of records (whose own block starts at 386) or a page
// of texts (whose texts start at 380). Every record must be read once.
func TestReadABSRunOn(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	var bl builder
	txt := msg(t0, "ZCZC ZZ00", "YAND TEST", "NNNN")
	tp, _ := bl.put(txt) // index in bl.pages; it lands at file page 3 (after the magic page and two pages of records)

	rec := func(i, page int) []byte {
		r := make([]byte, recLen)
		tt := t0.Add(time.Duration(i) * time.Minute)
		r[0] = 0xFC
		binary.LittleEndian.PutUint32(r[1:], uint32(int(tt.Unix()/86400)+719163))
		binary.LittleEndian.PutUint32(r[5:], uint32(tt.Hour()*3600000+tt.Minute()*60000))
		binary.LittleEndian.PutUint32(r[9:], 518)
		binary.LittleEndian.PutUint64(r[13:], math.Float64bits(50))
		copy(r[21:], "Z\x00Z\x00")
		copy(r[25:], "00")
		copy(r[31:], "UNID")
		binary.LittleEndian.PutUint32(r[107:], uint32(page))
		return r
	}
	// the data stream of pages 1, 2 and 3: block A (34 records) at page 1 offset 386, block B (34) at page 2 offset 386,
	// page 3 the texts (with the run-on of block B in front of them)
	stream := make([]byte, 3*dataLen)
	n := 0
	for b := 0; b < 2; b++ {
		at := b*dataLen + 386
		for i := 0; i < 34; i++ {
			pg := 999 // no text
			if n == 0 {
				pg = tp + 3
			}
			copy(stream[at+i*recLen:], rec(n, pg))
			n++
		}
	}
	copy(stream[2*dataLen+hdrAt:], bl.pages[tp][hdrAt:])

	var out bytes.Buffer
	first := make([]byte, pageSize)
	copy(first, Magic)
	binary.LittleEndian.PutUint16(first[26:], pageSize)
	copy(first[hdrAt:], "ABSP")
	out.Write(first)
	for i, typ := range []int{typeRows, typeRows, typeBlobs} {
		d := stream[i*dataLen : (i+1)*dataLen]
		p := make([]byte, pageSize)
		copy(p, d[:hdrAt])
		copy(p[hdrAt:], "ABSP")
		binary.LittleEndian.PutUint16(p[hdrAt+8:], uint16(typ))
		copy(p[hdrAt+hdrLen:], d[hdrAt:])
		out.Write(p)
	}
	data := out.Bytes()
	recs, st, err := ReadABS(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 68 || st.Rows != 68 {
		t.Fatalf("records %d, stats %+v: want 68", len(recs), st)
	}
	seen := map[time.Time]bool{}
	for _, r := range recs {
		if seen[r.Received] {
			t.Fatalf("record at %v read twice", r.Received)
		}
		seen[r.Received] = true
	}
	for i := 0; i < 68; i++ {
		if !seen[t0.Add(time.Duration(i)*time.Minute)] {
			t.Fatalf("record %d missing", i)
		}
	}
	if len(recs[0].Lines) != 3 || recs[0].Lines[0].Text != "ZCZC ZZ00" {
		t.Fatalf("text of the first record: %+v", recs[0].Lines)
	}
}

// TestReadABSTextRunOn: the header of a text may begin in the very last bytes of a page (here 3), and the texts of a group that
// run on past their page go on at the start of the next page even when that is a page of records (whose records begin at 386).
func TestReadABSTextRunOn(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 3, 27, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)
	a := msg(t0, "ZCZC BE73")
	a += strings.Repeat("X", dataLen-3-(hdrAt+24)-len(a)) // the header of the next text begins 3 bytes before the end of the page
	b := msg(t1, "ZCZC ZZ00", "YAND TEST P2518 START", "NNNN")
	var bl builder
	pg, _ := bl.put(a, b)
	if len(bl.pages) != 2 {
		t.Fatalf("builder made %d pages", len(bl.pages))
	}
	rows := bl.pages[1] // the run-on of the second text, then the block of records at 386
	if !bytes.Contains(rows[:hdrAt], []byte("YAND TEST")) {
		t.Fatal("the second text does not run on into the start of the next page")
	}
	for i, tt := range []time.Time{t0, t1} {
		r := rows[386+i*recLen : 386+(i+1)*recLen]
		r[0] = 0xFC
		binary.LittleEndian.PutUint32(r[1:], uint32(int(tt.Unix()/86400)+719163))
		binary.LittleEndian.PutUint32(r[5:], uint32(tt.Hour()*3600000+tt.Minute()*60000))
		binary.LittleEndian.PutUint32(r[9:], 518)
		binary.LittleEndian.PutUint64(r[13:], math.Float64bits(50))
		copy(r[31:], "UNID")
		binary.LittleEndian.PutUint32(r[107:], uint32(pg+1)) // the texts are in file page 1
		binary.LittleEndian.PutUint16(r[111:], uint16(i))
	}
	var out bytes.Buffer
	first := make([]byte, pageSize)
	copy(first, Magic)
	binary.LittleEndian.PutUint16(first[26:], pageSize)
	copy(first[hdrAt:], "ABSP")
	out.Write(first)
	for i, typ := range []int{typeBlobs, typeRows} {
		d := bl.pages[i]
		p := make([]byte, pageSize)
		copy(p, d[:hdrAt])
		copy(p[hdrAt:], "ABSP")
		binary.LittleEndian.PutUint16(p[hdrAt+8:], uint16(typ))
		copy(p[hdrAt+hdrLen:], d[hdrAt:])
		out.Write(p)
	}
	data := out.Bytes()
	recs, st, err := ReadABS(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || st.NoText != 0 {
		t.Fatalf("records %d, stats %+v", len(recs), st)
	}
	if l := recs[1].Lines; len(l) != 3 || l[1].Text != "YAND TEST P2518 START" {
		t.Fatalf("text of the second record: %+v", l)
	}
}
