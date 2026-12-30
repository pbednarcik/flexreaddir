package frd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// roomy is buf with textSlack bytes past it, as a Lister's buffer has.
func roomy(buf []byte) []byte { return append(slices.Clone(buf), make([]byte, textSlack)...) }

// lentEntries is s's entries over text, each with its stamps where text
// carries them, its names copied.
func lentEntries(s *lent, text []byte, stamps bool) []Entry {
	var es []Entry
	ls := Listing{s: s, text: text, recs: s.recs}
	for i := range ls.Len() {
		e := Entry{Name: strings.Clone(ls.Name(i)), Type: ls.Type(i)}
		if stamps && e.Type.IsRegular() {
			readStamp(text, ls.recs[i], &e)
		}
		es = append(es, e)
	}
	return es
}

// sameWhy is whether a and b are the same failure: the same text, or none.
func sameWhy(a, b error) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// lendDirents is parseDirents under namesOnly by way of the lent path.
func lendDirents(buf []byte, stat func([]byte, *Entry) (bool, error)) ([]Entry, error) {
	var s lent
	text := roomy(buf)
	unknown, err := s.addDirents(text, 0, len(buf))
	if unknown {
		if serr := s.settle(0, text, stat); serr != nil {
			err = serr
		}
	}
	return lentEntries(&s, text, false), err
}

func lendDirentries(buf []byte, stat func([]byte, *Entry) (bool, error)) ([]Entry, error) {
	var s lent
	text := roomy(buf)
	unknown, err := s.addDirentries(text, 0, len(buf))
	if unknown {
		if serr := s.settle(0, text, stat); serr != nil {
			err = serr
		}
	}
	return lentEntries(&s, text, false), err
}

func lendRecords(buf []byte, n int, persistent func(uint64) bool) ([]Entry, int, error) {
	var s lent
	text := slices.Clone(buf)
	end, err := s.addRecords(text, 0, n, persistent)
	return lentEntries(&s, text, true), end, err
}

func lendFullInfo(buf []byte, l layout, names, attrs bool) ([]Entry, error) {
	var s lent
	text, err := s.addFullInfos(nil, buf, l, names, attrs)
	return lentEntries(&s, text, !names), err
}

// typedByName is a stat that knows a name's type from its first letter, and
// neither finds "gone..." nor may look at "bad...".
func typedByName(name []byte, e *Entry) (bool, error) {
	switch {
	case strings.HasPrefix(string(name), "gone"):
		return false, nil
	case strings.HasPrefix(string(name), "bad"):
		return false, &os.PathError{Op: "stat", Path: string(name), Err: syscall.EACCES}
	case name[0] == 'd':
		e.Type = fs.ModeDir
	}
	return true, nil
}

// Each list of records gives the same names, types and error lent and copied.
func TestLentRecordsAreTheEntries(t *testing.T) {
	type make1 = func(name string, dtype byte) []byte
	short := func(b []byte) []byte { return b[:len(b)-1] }
	noNUL := func(m make1) []byte { // the name fills its record
		b := m("abcdefgh", dtRegular)
		for i := len(b) - 1; b[i] == 0; i-- {
			b[i] = 'z'
		}
		return b
	}
	for _, sys := range []struct {
		name  string
		one   make1
		entry func([]byte, func([]byte, *Entry) (bool, error)) ([]Entry, error)
		lent  func([]byte, func([]byte, *Entry) (bool, error)) ([]Entry, error)
	}{
		{"linux", dirent, func(b []byte, stat func([]byte, *Entry) (bool, error)) ([]Entry, error) {
			return parseDirents(nil, b, stat, true)
		}, lendDirents},
		{"macOS", direntry, func(b []byte, stat func([]byte, *Entry) (bool, error)) ([]Entry, error) {
			return parseDirentries(nil, b, stat)
		}, lendDirentries},
	} {
		m := sys.one
		every := []byte{}
		for i := range 256 {
			every = append(every, m(fmt.Sprintf("t%d", i), byte(i))...)
		}
		lengths := []byte{}
		for n := 1; n <= 255; n++ {
			lengths = append(lengths, m(strings.Repeat("x", n), dtRegular)...)
		}
		whole := m("a.go", dtRegular)
		badLength := func(n uint16) []byte {
			b := slices.Clone(whole)
			binary.NativeEndian.PutUint16(b[16:], n)
			return b
		}
		for name, buf := range map[string][]byte{
			"nothing":             nil,
			"dots":                slices.Concat(m(".", dtDir), m("..", dtDir)),
			"dotted":              slices.Concat(m(".", dtDir), m("..", dtDir), m("...", dtRegular), m(".a", dtDir), m("..a", dtLink)),
			"every type":          every,
			"every length":        lengths,
			"unknown":             slices.Concat(m("a", dtRegular), m("dir", dtUnknown), m("gone", dtUnknown), m("file", dtUnknown)),
			"a stat fails":        slices.Concat(m("a", dtRegular), m("bad", dtUnknown), m("dir", dtUnknown)),
			"a stat, then a tear": slices.Concat(m("a", dtRegular), m("bad", dtUnknown), short(whole)),
			"torn header":         slices.Concat(whole, whole[:10]),
			"torn record":         slices.Concat(whole, short(whole)),
			"length 0":            slices.Concat(whole, badLength(0)),
			"length too long":     slices.Concat(whole, badLength(4096)),
			"length the header's": slices.Concat(whole, badLength(direntHeader)),
			"no name":             slices.Concat(whole, m("", dtRegular)),
			"no NUL":              slices.Concat(whole, noNUL(m)),
			"no NUL, then more":   slices.Concat(noNUL(m), whole),
		} {
			want, wantErr := sys.entry(buf, typedByName)
			got, err := sys.lent(buf, typedByName)
			if !slices.Equal(got, want) || !sameWhy(err, wantErr) {
				t.Errorf("%s, %s: lent %+v, %v; the entries are %+v, %v", sys.name, name, got, err, want, wantErr)
			}
		}
	}
}

// A deleted record gives no name, and a name's length must be the one its
// NUL gives.
func TestALentDirentryIsCheckedAsAnEntryIs(t *testing.T) {
	inner, longer := direntry("abc", dtRegular), direntry("abc", dtRegular)
	inner[direntryHeader+1] = 0
	binary.LittleEndian.PutUint16(longer[18:], 4)
	next := direntry("next", dtRegular) // its first byte, not 0, and its second, 0, end the name before it
	into := []byte("abcdef")
	into = append(slices.Clone(next[:direntryHeader]), into...)
	binary.LittleEndian.PutUint16(into[16:], uint16(len(into)))
	binary.LittleEndian.PutUint16(into[18:], 7)
	for name, buf := range map[string][]byte{
		"deleted":        slices.Concat(direntryIno("", dtRegular, 0), direntry("a", dtRegular)),
		"a NUL within":   inner,
		"longer by one":  longer,
		"into the next":  append(into, next...),
		"whiteout":       direntry("w", dtWhiteout),
		"NUL at the end": direntry(strings.Repeat("y", 1000), dtRegular),
	} {
		want, wantErr := parseDirentries(nil, buf, typedByName)
		got, err := lendDirentries(buf, typedByName)
		if !slices.Equal(got, want) || !sameWhy(err, wantErr) {
			t.Errorf("%s: lent %+v, %v; the entries are %+v, %v", name, got, err, want, wantErr)
		}
	}
}

func TestLentAttributeRecordsAreTheEntries(t *testing.T) {
	keepOne := func(fsid uint64) bool { return fsid == 1 }
	many := make([]rec, 100)
	for i := range many {
		many[i] = rec{common: every, file: attrDataLength, name: strings.Repeat("n", i+1), objtype: uint32(i % 9), size: int64(i), sec: int64(i), chg: 5, fileID: uint64(i), fsid: uint64(i / 9 % 3)}
	}
	for name, rs := range map[string][]rec{
		"many":           many,
		"no change time": {{common: attrName | attrObjtype | attrModtime, file: attrDataLength, name: "old.go", objtype: typeRegular, size: 1, sec: 9}},
		"least header":   {{common: attrName | attrObjtype, name: "x", objtype: typeRegular}},
		"gone":           {{common: attrName | attrError, errno: errnoNotExist, name: "gone"}, {common: every, name: "d", objtype: typeDir}},
		"an error":       {{common: every, file: attrDataLength, name: "a", objtype: typeRegular}, {common: attrName | attrError, errno: 13, name: "b"}},
	} {
		buf := records(rs...)
		for n := range len(rs) + 2 {
			want, wantEnd, wantErr := parseRecords(nil, buf, n, keepOne)
			got, end, err := lendRecords(buf, n, keepOne)
			if !slices.Equal(got, want) || end != wantEnd || !sameWhy(err, wantErr) {
				t.Errorf("%s, %d records: lent %+v to %d, %v; the entries are %+v to %d, %v", name, n, got, end, err, want, wantEnd, wantErr)
			}
		}
	}
}

func TestLentWindowsRecordsAreTheEntries(t *testing.T) {
	var many []finfo
	for i := range 100 {
		many = append(many, finfo{name: strings.Repeat("ü", i+1), attrs: uint32(i%2) * attrDirectory, size: int64(i), writeTime: int64(i) + windowsEpoch, lo: uint64(i), hi: uint64(i % 5 / 4)})
	}
	for _, l := range []layout{fullDirInfo, idExtdDirInfo} {
		for name, rs := range map[string][]finfo{
			"many": many,
			"dots": {{name: "."}, {name: ".."}},
			"tags": {
				{name: "junction", attrs: attrDirectory | attrReparsePoint, tag: tagMountPoint},
				{name: "link", attrs: attrReparsePoint, tag: tagSymlink},
				{name: "dirlink", attrs: attrDirectory | attrReparsePoint, tag: tagSymlink},
				{name: "socket", attrs: attrReparsePoint, tag: tagAFUnix},
				{name: "dirsocket", attrs: attrDirectory | attrReparsePoint, tag: tagAFUnix},
				{name: "dedup", attrs: attrReparsePoint, tag: tagDedup, size: 3},
				{name: "cloud", attrs: attrDirectory | attrReparsePoint, tag: 0x9000001A},
				{name: "odd", attrs: attrReparsePoint, tag: 0x1},
			},
		} {
			buf := finfosIn(l, rs...)
			for _, names := range []bool{false, true} {
				want, wantErr := parseFullInfo(nil, buf, l, names)
				for _, attrs := range []bool{false, true} {
					got, err := lendFullInfo(buf, l, names, attrs)
					if !slices.Equal(got, want) || !sameWhy(err, wantErr) {
						t.Errorf("%s, names %v, attributes %v: lent %+v, %v; the entries are %+v, %v", name, names, attrs, got, err, want, wantErr)
					}
				}
			}
		}
	}
}

// Where a record holds a reparse point's tag it holds another entry's extended
// attributes' size, which is no tag.
func TestTheKeptTagIsAReparsePointsAlone(t *testing.T) {
	for _, l := range []layout{fullDirInfo, idExtdDirInfo} {
		for _, r := range []struct {
			finfo
			tag uint32
		}{
			{finfo{name: "a", attrs: 0x20, tag: 77, size: 5, writeTime: 9}, 0},
			{finfo{name: "a", attrs: attrDirectory, tag: 77}, 0},
			{finfo{name: "a", attrs: 0x20 | attrReparsePoint, tag: tagSymlink, size: 5, writeTime: 9}, tagSymlink},
		} {
			got := appendAttributes([]byte("text"), r.bytes(l, 0), l)[len("text"):]
			le := binary.LittleEndian
			if tag := le.Uint32(got[36:]); tag != r.tag || le.Uint32(got[32:]) != r.attrs || int64(le.Uint64(got[24:])) != r.size {
				t.Errorf("layout %v: %+v is kept with tag %#x, want %#x: % x", l, r.finfo, tag, r.tag, got)
			}
		}
	}
}

// A name too long for a record of the listing is no system's.
func TestALentNameTooLongIsMalformed(t *testing.T) {
	long := strings.Repeat("ü", nameMax/2)
	for name, want := range map[string]error{long + "a": nil, long + "aa": ErrMalformed} {
		if _, err := lendFullInfo(finfos(finfo{name: name}), idExtdDirInfo, true, false); !errors.Is(err, want) {
			t.Errorf("a Windows name of %d bytes: %v, want %v", len(name), err, want)
		}
		if _, _, err := lendRecords(records(rec{common: every, name: name, objtype: typeDir}), 1, keepIDs); !errors.Is(err, want) {
			t.Errorf("a macOS name of %d bytes: %v, want %v", len(name), err, want)
		}
	}
}

// flagsByByte is the flags of name a byte at a time.
func flagsByByte(name string) (f NameFlags) {
	for i := range len(name) {
		if name[i] > 0x7f {
			f |= NameNonASCII
		}
	}
	if strings.HasPrefix(name, ".") {
		f |= NameDot
	}
	return f
}

// Every byte value at every place of names of every length to 20 gives the
// flags a loop over the bytes gives, on each way a name is read.
func TestFlagsSayWhatTheNameHolds(t *testing.T) {
	for n := 1; n <= 20; n++ {
		for at := range n {
			for c := 1; c < 256; c++ {
				b := []byte(strings.Repeat("a", n))
				b[at] = byte(c)
				name := string(b)
				want := flagsByByte(name)
				if got := flagsOf(b); got != want {
					t.Fatalf("flagsOf(%q) = %b, want %b", name, got, want)
				}
				if name == "." || name == ".." {
					continue
				}
				var s lent
				// What follows a name, and its NUL, is not the name's.
				rec, mac := dirent(name, dtRegular), direntry(name, dtRegular)
				for i := direntHeader + n + 1; i < len(rec); i++ {
					rec[i] = 0xff
				}
				for i := direntryHeader + n + 1; i < len(mac); i++ {
					mac[i] = 0xff
				}
				_, err := s.addDirents(roomy(rec), 0, len(rec))
				_, macErr := s.addDirentries(roomy(mac), 0, len(mac))
				if err != nil || macErr != nil || len(s.recs) != 2 {
					t.Fatalf("%q: lent %+v, %v and %v", name, s.recs, err, macErr)
				}
				for _, r := range s.recs {
					if r.flags != want || int(r.size) != n {
						t.Fatalf("%q: lent %+v; want flags %b and %d bytes", name, r, want, n)
					}
				}
			}
		}
	}
}

func TestAKindIsTheTypeItCameFrom(t *testing.T) {
	for kind, mode := range kindModes {
		if mode == 0 && kind != dtRegular {
			continue
		}
		if got := kindModes[kindOf(mode)&15]; got != mode {
			t.Errorf("kind %d is %v, which goes back to %v", kind, mode, got)
		}
	}
	for attrs := range uint32(4) {
		for _, tag := range []uint32{0, 1, tagMountPoint, tagSymlink, tagDedup, tagAFUnix, 0x9000001A} {
			mode := attrMode(attrs&1*attrDirectory|attrs>>1*attrReparsePoint, tag)
			if got := kindModes[kindOf(mode)&15]; got != mode {
				t.Errorf("attributes %b, tag %#x: %v becomes %v", attrs, tag, mode, got)
			}
		}
	}
}

// What a large listing made is let go once the small ones since have together
// read twice what it holds, and a large one between them begins that anew.
func TestALentListingLetsGoWhatSmallOnesHaveNoUseFor(t *testing.T) {
	const size = 4 * textKept
	s := &lent{
		text:  make([]byte, size),
		recs:  make([]lentName, 1, 2*recsKept),
		pairs: make([]sortPair, 2*pairsKept),
	}
	held := func(used int) bool {
		s.used = used
		s.begin(0, "", false)
		if s.used != 0 || len(s.recs) != 0 || (s.text == nil) != (s.recs == nil) || (s.text == nil) != (s.pairs == nil) {
			t.Fatalf("after %d bytes: %d of text, %d records, %d pairs, %d used", used, len(s.text), cap(s.recs), cap(s.pairs), s.used)
		}
		return s.text != nil
	}
	few := 2*size/textRoom - 1 // each counts as the least it offered the kernel
	for round := range 2 {
		for i := range few {
			if !held(i % 100) {
				t.Fatalf("round %d: let go after %d small listings", round, i+1)
			}
		}
		if !held(size / 4) {
			t.Fatalf("round %d: let go after a listing that filled a quarter", round)
		}
	}
	n := 0
	for held(size/4 - 1) {
		n++
	}
	if n != 8 {
		t.Errorf("let go at listing %d of just under a quarter, want the ninth", n+1)
	}
	s = &lent{text: make([]byte, textKept), recs: make([]lentName, 1, recsKept), pairs: make([]sortPair, pairsKept)}
	for range 4 * textKept / textRoom {
		if !held(0) {
			t.Fatal("what a small listing takes was let go")
		}
	}
}

// Each of the three is let go for its own size, whatever the other two hold: a
// Lister that never sorts has no pairs, one that lists within its own buffer
// has no text, and short names on Windows take less text than records.
func TestWhatALargeListingMadeIsLetGoWhereItMadeButOne(t *testing.T) {
	for _, c := range []struct {
		name              string
		text, recs, pairs int
		used, names       int // the least that still has use for it
	}{
		{"never sorted", 4 * textKept, recsKept, 0, textKept, 1},
		{"few sorted", 4 * textKept, recsKept, 2 * (sortRun + 1), textKept, 1},
		{"sorted within the Lister's buffer", 0, recsKept, 4 * pairsKept, 0, pairsKept / 2},
		{"short names", textKept, 4 * recsKept, 0, 1, recsKept},
	} {
		s := &lent{text: make([]byte, c.text), recs: make([]lentName, 0, c.recs), pairs: make([]sortPair, c.pairs)}
		kept := func(used, names int) bool {
			s.used, s.recs = used, s.recs[:names]
			s.begin(0, "", false)
			return s.recs != nil
		}
		// As many as read twice what it holds, as much as growing to it makes,
		// each counted as the least it offered the kernel.
		most := 2 * max(c.text, 8*c.recs, 16*c.pairs) / textRoom
		for round := range 2 {
			for i := range most - 1 {
				if !kept(1, 5) {
					t.Fatalf("%s, round %d: let go after %d listings of five names, want %d", c.name, round, i+1, most)
				}
			}
			if !kept(c.used, c.names) {
				t.Fatalf("%s, round %d: let go after a listing that had use for it", c.name, round)
			}
		}
		for range most - 1 {
			kept(1, 5)
		}
		if kept(1, 5) || s.text != nil || s.pairs != nil {
			t.Errorf("%s: %d of text, %d records and %d pairs held after %d listings of five names",
				c.name, cap(s.text), cap(s.recs), cap(s.pairs), most)
		}
	}
}

func TestAListingPastTheBoundIsRefused(t *testing.T) {
	b, err := grown([]byte("abcd"), 3)
	if err != nil || string(b) != "abc\x00\x00\x00\x00\x00" {
		t.Errorf("grown = %q, %v", b, err)
	}
	if _, err := grown(make([]byte, textMax/2+1), 0); !errors.Is(err, syscall.EOVERFLOW) {
		t.Errorf("a buffer past the bound: %v, want EOVERFLOW", err)
	}
}

// lentNames is a sort's input: records over one text, each with its place in
// the kind and flags so that a wrong order of equal names shows.
func lentNames(names []string) (text []byte, recs []lentName) {
	for i, name := range names {
		recs = append(recs, lentName{off: uint32(len(text)), size: uint16(len(name)), kind: uint8(i >> 8), flags: NameFlags(i)})
		text = append(text, name...)
	}
	return append(text, make([]byte, textSlack)...), recs
}

func checkLentSort(t *testing.T, s *lent, names []string) {
	t.Helper()
	text, recs := lentNames(names)
	want := slices.Clone(recs)
	slices.SortStableFunc(want, func(a, b lentName) int { return strings.Compare(a.in(text), b.in(text)) })
	s.sort(text, recs)
	if !slices.Equal(recs, want) {
		t.Fatalf("%d names sorted wrong: %.200q", len(names), names)
	}
}

// A record is a word and a pair a key and that word, so what sorts pairs may
// move the record as eight bytes it knows nothing of.
func TestTheRecordsAreWords(t *testing.T) {
	if n := unsafe.Sizeof(lentName{}); n != 8 {
		t.Errorf("a record is %d bytes, want 8", n)
	}
	if n, at := unsafe.Sizeof(sortPair{}), unsafe.Offsetof(sortPair{}.rec); n != 16 || at != 8 {
		t.Errorf("a pair is %d bytes with its record at %d, want 16 and 8", n, at)
	}
}

// A record read over a text it was not made for, as a name taken after the
// Lister's next call is, panics rather than reach past the text.
func TestALentNameNeverReachesPastItsText(t *testing.T) {
	text := []byte("name")
	if got := (lentName{off: 1, size: 3}).in(text); got != "ame" {
		t.Fatalf("a record that ends with its text gives %q", got)
	}
	for _, r := range []lentName{{off: 1, size: 4}, {off: 1 << 30, size: 1}, {off: 5}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%+v over %d bytes did not panic", r, len(text))
				}
			}()
			_ = r.in(text[:len(text):len(text)])
		}()
	}
}
