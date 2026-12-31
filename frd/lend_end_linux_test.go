package frd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// direntAt is dirent with the offset off.
func direntAt(name string, off uint64) []byte {
	rec := dirent(name, dtRegular)
	binary.NativeEndian.PutUint64(rec[8:], off)
	return rec
}

func TestOnlyTheEndsOffsetWithRoomForOneMoreRecordEndsAListing(t *testing.T) {
	if most := len(dirent(strings.Repeat("a", unix.NAME_MAX), dtRegular)); direntMost != most {
		t.Errorf("direntMost is %d, want %d", direntMost, most)
	}
	for _, c := range []struct {
		off  uint64
		room int
		want bool
	}{
		{math.MaxInt64, direntMost, true},
		{math.MaxInt64, direntMost - 1, false},
		{math.MaxInt64 - 1, 1 << 16, false},
		{math.MaxInt32, 1 << 16, false},
		{math.MaxUint64, 1 << 16, false},
		{0, 1 << 16, false},
	} {
		if got := ended(slices.Concat(direntAt("a", 7), direntAt("longer-name.go", c.off)), c.room); got != c.want {
			t.Errorf("offset %#x, room %d: %v, want %v", c.off, c.room, got, c.want)
		}
	}
	if ended(slices.Concat(direntAt("a", math.MaxInt64), direntAt("b", 7)), 1<<16) {
		t.Error("the offset of a record before the last ended the listing")
	}
}

// What a Listing leaves out may be the read's last record, or its only ones.
func TestALentReadEndsAtItsLastRecordKeptOrNot(t *testing.T) {
	gone := direntAt("a-longer-name-gone.go", math.MaxInt64)
	gone[direntHeader-1] = dtUnknown
	for _, c := range []struct {
		what string
		read []byte
		want bool
	}{
		{"a file last", slices.Concat(direntAt(".", 1), direntAt("..", 2), direntAt("a", math.MaxInt64)), true},
		{"a dot last", slices.Concat(direntAt("..", 1), direntAt("a", 2), direntAt(".", math.MaxInt64)), true},
		{"both dots last", slices.Concat(direntAt("a", 1), direntAt("..", 2), direntAt(".", math.MaxInt64)), true},
		{"the dots alone", slices.Concat(direntAt(".", 1), direntAt("..", math.MaxInt64)), true},
		{"a name removed since last", slices.Concat(direntAt("a", 1), gone), true},
		{"a name removed since alone", gone, true},
		{"a dot last, not the end", slices.Concat(direntAt("a", 1), direntAt(".", 2)), false},
		{"the dots alone, not the end", slices.Concat(direntAt(".", 1), direntAt("..", 2)), false},
	} {
		before := direntAt(".", 3) // a read before it
		buf := append(slices.Concat(before, c.read), make([]byte, direntMost+textSlack)...)
		s := lent{used: len(before)}
		if _, err := s.addDirents(buf, 0, s.used); err != nil {
			t.Fatal(err)
		}
		if _, err := s.addDirents(buf, s.used, s.used+len(c.read)); err != nil {
			t.Fatal(err)
		}
		if err := s.settle(0, buf, func([]byte, *Entry) (bool, error) { return false, nil }); err != nil {
			t.Fatal(err)
		}
		s.used += len(c.read)
		if got := s.ended(buf); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// A read whose last record is cut short, or has no room for a name, is refused
// where its records are read, so it never ends a listing.
func TestALentReadCutShortIsMalformedAndEndsNothing(t *testing.T) {
	whole := slices.Concat(direntAt("a", 1), direntAt("a-longer-name", math.MaxInt64))
	dot := slices.Concat(direntAt("a", 1), direntAt(".", math.MaxInt64))
	for what, read := range map[string][]byte{
		"a last record cut short":    whole[:len(whole)-8],
		"a last record with no name": dot[:len(dot)-8],
	} {
		var s lent
		if _, err := s.addDirents(append(slices.Clone(read), make([]byte, direntMost+textSlack)...), 0, len(read)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v, want %v", what, err, ErrMalformed)
		}
	}
}

// filesOf makes a directory of n files.
func filesOf(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("a-name-of-some-length-%05d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// With EndMarked a listing holds what it holds without, from an empty directory
// to one of many reads, and leaves the descriptor at its end; under Rewind the
// next holds it all again.
func TestEndMarkedListsAll(t *testing.T) {
	for _, n := range []int{0, 1, 3, 700, 5000} {
		dir := filesOf(t, n)
		list := func(l *Lister, fd uintptr, lend bool) (names []string) {
			if lend {
				ls, err := l.Lend(fd, dir)
				if err != nil {
					t.Fatal(err)
				}
				for i := range ls.Len() {
					names = append(names, string([]byte(ls.Name(i))))
				}
				return names
			}
			es, err := l.AppendHandle(nil, fd, dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range es {
				names = append(names, e.Name)
			}
			return names
		}
		for _, lend := range []bool{true, false} {
			var lists [2][]string
			for i, marked := range []bool{false, true} {
				fd := openRaw(t, dir)
				l := &Lister{Names: true, EndMarked: marked}
				lists[i] = list(l, fd, lend)
				if left, err := unix.Getdents(int(fd), make([]byte, 4096)); left != 0 || err != nil {
					t.Errorf("%d files, lent %v, EndMarked %v: %d bytes left, %v", n, lend, marked, left, err)
				}
				l.Rewind = true
				if again := list(l, fd, lend); !slices.Equal(again, lists[i]) {
					t.Errorf("%d files, lent %v, EndMarked %v: rewound %d are listed, before %d", n, lend, marked, len(again), len(lists[i]))
				}
				mustCloseRaw(t, fd)
			}
			if len(lists[0]) != n || !slices.Equal(lists[0], lists[1]) {
				t.Errorf("%d files, lent %v: %d listed without EndMarked and %d with it", n, lend, len(lists[0]), len(lists[1]))
			}
		}
	}
}

// A directory of a single read, where "." and ".." fall anywhere among the names
// and may come last, is listed in full by the mark, whatever its size.
func TestEndMarkedNamesEveryEntryOfASmallDirectory(t *testing.T) {
	for n := range 70 {
		dir := filesOf(t, n)
		var lists [2][]Entry
		for i, marked := range []bool{false, true} {
			fd := openRaw(t, dir)
			l := Lister{Names: true, EndMarked: marked}
			ls, err := l.Lend(fd, dir)
			if err != nil {
				t.Fatal(err)
			}
			lists[i] = lentAll(t, ls)
			mustCloseRaw(t, fd)
		}
		if len(lists[1]) != n || !slices.Equal(lists[0], lists[1]) {
			t.Errorf("%d files: %d names by the mark, %d without", n, len(lists[1]), len(lists[0]))
		}
	}
}

// What EndMarked says of ext4 holds of the one the test runs on: whatever the
// buffer, no record before a directory's last has the end's offset.
func TestExt4MarksTheEndAlone(t *testing.T) {
	var st unix.Statfs_t
	if err := unix.Statfs(t.TempDir(), &st); err != nil {
		t.Fatal(err)
	}
	if uint32(st.Type) != unix.EXT4_SUPER_MAGIC {
		t.Skipf("the temporary directory is on a file system of type %#x", st.Type)
	}
	marked := 0
	for _, n := range []int{0, 1, 3, 700, 5000} {
		dir := filesOf(t, n)
		for _, size := range []int{direntMost, 4096, 1 << 16} {
			fd := openRaw(t, dir)
			var offsets []uint64
			for buf := make([]byte, size); ; {
				got, err := unix.Getdents(int(fd), buf)
				if err != nil {
					t.Fatal(err)
				}
				if got == 0 {
					break
				}
				for at := 0; at < got; at += int(binary.NativeEndian.Uint16(buf[at+16:])) {
					offsets = append(offsets, binary.NativeEndian.Uint64(buf[at+8:]))
				}
			}
			mustCloseRaw(t, fd)
			switch slices.Index(offsets, math.MaxInt64) {
			case n + 1:
				marked++
			case -1:
			default:
				t.Errorf("%d files, %d bytes a read: a record before the last of %d has the end's offset", n, size, len(offsets))
			}
			if len(offsets) != n+2 {
				t.Errorf("%d files, %d bytes a read: %d records, want %d", n, size, len(offsets), n+2)
			}
		}
	}
	if marked == 0 {
		t.Skip("this one marks no directory's end: it has no hash index, or the process is of 32 bits")
	}
}
