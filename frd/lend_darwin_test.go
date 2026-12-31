package frd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// statAsks is whether a Listing's Stat asks the kernel.
const statAsks = false

// lentBlockIsItsOwn is whether the call named leaves lent names alone here.
func lentBlockIsItsOwn(string) bool { return false }

// /dev/fd's records carry no type under Names, and without it the listing
// stops at a descriptor nothing describes: Lend does as AppendHandle does.
func TestLendInDevFdIsAppendHandles(t *testing.T) {
	const dir = "/dev/fd"
	shm := openSharedMemory(t)
	defer mustCloseRaw(t, shm)
	for _, names := range []bool{false, true} {
		fd := openRaw(t, dir)
		l := Lister{Names: names, Rewind: true}
		entries, want := l.AppendHandle(nil, fd, dir)
		ls, err := l.Lend(fd, dir)
		lent := lentAll(t, ls)
		if !slices.Equal(lent, entries) || !sameWhy(err, want) || !names && !errors.Is(err, syscall.EBADF) {
			t.Errorf("names %v: lent %+v, %v\nthe entries are %+v, %v", names, lent, err, entries, want)
		}
		mustCloseRaw(t, fd)
	}
}

// On volumes that give no change time, or ids that do not persist, a stamp
// is what AppendHandle lists, and a call that returned few records was not
// always the last: only a directory of several buffers shows it.
func TestLendOnOtherVolumesIsAppendHandles(t *testing.T) {
	for _, format := range []string{"HFS+", "MS-DOS", "ExFAT"} {
		t.Run(format, func(t *testing.T) {
			dir := filepath.Join(mountedImageOf(t, format, "96m"), "sub") // FAT's root holds few names
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			files := 3000
			if format == "HFS+" {
				files = 8000 // whose short calls are rarer
			}
			makeFiles(t, dir, files, func(i int) string { return fmt.Sprintf("%06d-%s", i, strings.Repeat("x", i*37%60)) })
			for _, names := range []bool{false, true} {
				entries, lent := both(t, dir, names)
				if len(entries) < files || !slices.Equal(lent, entries) {
					t.Errorf("names %v: %d names lent, %d listed, or they differ", names, len(lent), len(entries))
				}
			}
		})
	}
}

// What a Lister keeps of a large directory listed with stamps is its files'
// names, stamps and entries and room to grow by, not the records the system
// wrote them in.
func TestALargeStampedListingIsHeldPacked(t *testing.T) {
	dir := t.TempDir()
	const files = 20000
	name := func(i int) string { return fmt.Sprintf("file%06d.go", i) }
	makeFiles(t, dir, files, name)
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	l := Lister{Rewind: true}
	for range 2 {
		ls, err := l.Lend(fd, dir)
		if err != nil || ls.Len() != files {
			t.Fatalf("%d entries, %v", ls.Len(), err)
		}
		holds := files * (stampBytes + len(name(0)))
		if text, recs := cap(l.lent.text), 8*cap(l.lent.recs); text > 2*holds+textKept || recs > 2*8*files {
			t.Errorf("%d bytes of text and %d of entries for %d of names and stamps and %d of entries", text, recs, holds, 8*files)
		}
		if l.lent.used != holds {
			t.Errorf("%d bytes counted as used, want %d", l.lent.used, holds)
		}
	}
}

// A packed text has room for a word read at its last name, however the names
// fill it.
func TestAPackedTextEndsInSlack(t *testing.T) {
	buf := []byte(strings.Repeat("n", 64))
	for fill := textKept - 2*textSlack; fill <= textKept+1; fill++ {
		s := &lent{recs: make([]lentName, fill/64)}
		for i := range s.recs {
			s.recs[i] = lentName{size: 64, kind: dtDir}
		}
		s.recs = append(s.recs, lentName{size: uint16(fill % 64), kind: dtDir})
		if end, err := s.pack(buf, 0, 0); err != nil || end != fill || len(s.text)-end < textSlack {
			t.Fatalf("%d bytes of names end at %d of %d, %v", fill, end, len(s.text), err)
		}
	}
}

// Names and stamps past the bound are refused before any memory is made for
// them, and what was packed before stays.
func TestAPackedTextPastTheBoundIsRefused(t *testing.T) {
	const at = textMax - textSlack
	s := &lent{recs: []lentName{{size: 1, kind: dtDir}}}
	if end, err := s.pack([]byte("n"), 0, at); end != at || !errors.Is(err, syscall.EOVERFLOW) || s.text != nil {
		t.Errorf("one byte past the bound ends at %d of %d, %v; want EOVERFLOW at %d", end, len(s.text), err, at)
	}
}
