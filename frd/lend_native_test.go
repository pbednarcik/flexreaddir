//go:build darwin || linux || windows

package frd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// mixedTree writes a directory whose names differ in length, in letters and
// in type.
func mixedTree(t *testing.T) string {
	t.Helper()
	dir := listerTree(t)
	for _, name := range []string{".hidden", "Capital.go", "mixedCase", "größe.txt", "日本語", strings.Repeat("l", 200), "a"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", filepath.Join(dir, "link")); err != nil {
		t.Logf("no symlink: %v", err)
	}
	return dir
}

// lentAll is every entry of ls by Stat, its name copied, and fails t where
// Name or Type differ from Stat's.
func lentAll(t *testing.T, ls Listing) []Entry {
	t.Helper()
	es := make([]Entry, ls.Len())
	for i := range es {
		e, err := ls.Stat(i)
		if err != nil {
			t.Fatal(err)
		}
		if e.Name != ls.Name(i) || e.Type != ls.Type(i) {
			t.Fatalf("entry %d is %q, %v; its Stat says %q, %v", i, ls.Name(i), ls.Type(i), e.Name, e.Type)
		}
		if got, want := ls.Flags(i), flagsByByte(e.Name); got != want {
			t.Fatalf("%q: flags %b, want %b", e.Name, got, want)
		}
		e.Name = strings.Clone(e.Name)
		es[i] = e
	}
	return es
}

// both lists dir by AppendHandle and by Lend, each with a handle and a Lister
// of its own.
func both(t *testing.T, dir string, names bool) (entries, lent []Entry) {
	t.Helper()
	fd := openRaw(t, dir)
	a := Lister{Names: names}
	entries, err := a.AppendHandle(nil, fd, dir)
	mustCloseRaw(t, fd)
	if err != nil {
		t.Fatal(err)
	}
	fd = openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	b := Lister{Names: names}
	ls, err := b.Lend(fd, dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries, lentAll(t, ls)
}

func TestLendListsWhatAppendHandleLists(t *testing.T) {
	dir := mixedTree(t)
	for _, names := range []bool{false, true} {
		if entries, lent := both(t, dir, names); len(entries) < 29 || !slices.Equal(lent, entries) {
			t.Errorf("names %v: lent %+v\nthe entries are %+v", names, lent, entries)
		}
	}
	for _, names := range []bool{false, true} {
		if _, lent := both(t, t.TempDir(), names); len(lent) != 0 {
			t.Errorf("names %v: an empty directory lends %+v", names, lent)
		}
	}
}

// The names of every read of a directory larger than one buffer are valid at
// once, and a second listing by the same Lister gives the same.
func TestLendKeepsEveryNameOfALargeDirectory(t *testing.T) {
	const files = 4000
	dir := t.TempDir()
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d-%s", i, strings.Repeat("n", i%90))), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, names := range []bool{false, true} {
		entries, lent := both(t, dir, names)
		if len(entries) != files || !slices.Equal(lent, entries) {
			t.Errorf("names %v: %d names lent, %d listed, or they differ", names, len(lent), len(entries))
		}
		fd := openRaw(t, dir)
		l := Lister{Names: names, Rewind: true}
		for i := range 3 {
			ls, err := l.Lend(fd, dir)
			if err != nil || !slices.Equal(lentAll(t, ls), entries) {
				t.Errorf("names %v: listing %d of one Lister differs, %v", names, i, err)
			}
		}
		mustCloseRaw(t, fd)
	}
}

// Lend reads from the handle's position, and under Rewind from the first
// entry, and leaves the handle open.
func TestLendReadsFromTheHandlesPosition(t *testing.T) {
	dir := listerTree(t)
	for _, names := range []bool{false, true} {
		fd := openRaw(t, dir)
		l := Lister{Names: names}
		for i, want := range []int{21, 0, 21, 21} {
			l.Rewind = i > 1
			if ls, err := l.Lend(fd, dir); err != nil || ls.Len() != want {
				t.Errorf("names %v: listing %d lends %d names, %v; want %d", names, i, ls.Len(), err, want)
			}
		}
		mustCloseRaw(t, fd)
	}
}

func TestLendErrorsAreAppendHandles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.go")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fd := openRaw(t, file)
	for _, names := range []bool{false, true} {
		for _, rewind := range []bool{false, true} {
			l := Lister{Names: names, Rewind: rewind}
			_, want := l.AppendHandle(nil, fd, file)
			ls, err := l.Lend(fd, file)
			if pe, ok := errors.AsType[*os.PathError](err); !ok || pe.Path != file || !sameWhy(err, want) || ls.Len() != 0 {
				t.Errorf("names %v, rewind %v: Lend on a file = %v, want AppendHandle's %v", names, rewind, err, want)
			}
		}
	}
	mustCloseRaw(t, fd)
	var l Lister
	_, want := l.AppendHandle(nil, fd, file)
	if _, err := l.Lend(fd, file); err == nil || !sameWhy(err, want) {
		t.Errorf("Lend on a closed handle = %v, want AppendHandle's %v", err, want)
	}
}

func TestALentListingSorts(t *testing.T) {
	dir := mixedTree(t)
	entries, _ := both(t, dir, false)
	slices.SortStableFunc(entries, CompareName)
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	var l Lister
	ls, err := l.Lend(fd, dir)
	if err != nil {
		t.Fatal(err)
	}
	ls.SortByName()
	if got := lentAll(t, ls); !slices.Equal(got, entries) {
		t.Errorf("sorted %+v\nwant %+v", got, entries)
	}
	Listing{}.SortByName()
	if n := (Listing{}).Len(); n != 0 {
		t.Errorf("the zero Listing has %d entries", n)
	}
}

// A lent name is the Lister's: the next call writes another over it, whatever
// call that is, while a name copied out stays.
func TestALentNameIsValidUntilTheNextCall(t *testing.T) {
	one := func(name string) (string, uintptr) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		fd := openRaw(t, dir)
		t.Cleanup(func() { mustCloseRaw(t, fd) })
		return dir, fd
	}
	first, firstFD := one("first.go")
	second, secondFD := one("other.go")
	for call, next := range map[string]func(l *Lister) error{
		"Lend": func(l *Lister) error { _, err := l.Lend(secondFD, second); return err },
		"AppendHandle": func(l *Lister) error {
			// Windows lends decoded names, which AppendHandle does not write
			// over; the rule is one for all systems.
			_, err := l.AppendHandle(nil, secondFD, second)
			return err
		},
	} {
		l := Lister{Names: true, Rewind: true}
		ls, err := l.Lend(firstFD, first)
		if err != nil || ls.Len() != 1 {
			t.Fatalf("%d names, %v", ls.Len(), err)
		}
		lent := ls.Name(0)
		kept := strings.Clone(lent)
		if lent != "first.go" {
			t.Fatalf("listed %q", lent)
		}
		if err := next(&l); err != nil {
			t.Fatal(err)
		}
		if kept != "first.go" {
			t.Errorf("%s: a copied name became %q", call, kept)
		}
		if lent == "first.go" && !lentBlockIsItsOwn(call) {
			t.Errorf("%s: the lent name outlived the call; the comment says it does not", call)
		}
	}
}

// Stat names the file it could not describe: only a system whose listing
// holds no stamps asks for it, and finds it gone.
func TestStatOfAFileRemovedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a.go")
	if err := os.WriteFile(name, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	l := Lister{Rewind: true}
	ls, err := l.Lend(fd, dir)
	if err != nil || ls.Len() != 1 {
		t.Fatalf("%d names, %v", ls.Len(), err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	e, err := ls.Stat(0)
	if !statAsks {
		if err != nil || e.Size != 3 {
			t.Errorf("Stat = %+v, %v; want what the listing read", e, err)
		}
		return
	}
	pe, ok := errors.AsType[*os.PathError](err)
	if !errors.Is(err, fs.ErrNotExist) || !ok || pe.Path != name || e.Name != "a.go" {
		t.Errorf("Stat = %+v, %v; want fs.ErrNotExist naming %s", e, err, name)
	}
	if err := os.Mkdir(name, 0o755); err != nil {
		t.Fatal(err)
	}
	if e, err := ls.Stat(0); err != nil || e.Type != fs.ModeDir || e.Size != 0 || e.FileID != 0 {
		t.Errorf("Stat of a file a directory took the place of = %+v, %v; want a directory alone", e, err)
	}
	if e, err := lendNames(t, dir).Stat(0); err != nil || e != (Entry{Name: "a.go", Type: fs.ModeDir}) {
		t.Errorf("Stat under Names = %+v, %v", e, err)
	}
}

// lendNames lends dir's names from a handle it closes, which leaves a Stat
// that made a system call to fail.
func lendNames(t *testing.T, dir string) Listing {
	t.Helper()
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	l := Lister{Names: true}
	ls, err := l.Lend(fd, dir)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func TestStatUnderNamesAsksNothing(t *testing.T) {
	ls := lendNames(t, listerTree(t))
	for i := range ls.Len() {
		if e, err := ls.Stat(i); err != nil || e != (Entry{Name: ls.Name(i), Type: ls.Type(i)}) {
			t.Errorf("Stat = %+v, %v; want a name and a type", e, err)
		}
	}
}

// An error of Lend's holds a name of its own, for a caller that passes one the
// Lister lent it.
func TestLendsErrorKeepsItsName(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	for _, name := range []string{filepath.Join(dir, "first.go"), filepath.Join(other, "after.go")} {
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in, next, file := openRaw(t, dir), openRaw(t, other), openRaw(t, filepath.Join(dir, "first.go"))
	defer mustCloseRaw(t, in)
	defer mustCloseRaw(t, next)
	defer mustCloseRaw(t, file)
	var l Lister
	ls, err := l.Lend(in, dir)
	if err != nil || ls.Len() != 1 {
		t.Fatalf("%d names, %v", ls.Len(), err)
	}
	_, failed := l.Lend(file, ls.Name(0))
	if _, err := l.Lend(next, other); err != nil {
		t.Fatal(err)
	}
	if pe, ok := errors.AsType[*os.PathError](failed); !ok || pe.Path != "first.go" {
		t.Errorf("the kept error is %v, want one naming first.go", failed)
	}
}

// Several goroutines may read one Listing at once.
func TestAListingIsReadByManyAtOnce(t *testing.T) {
	dir := t.TempDir()
	const files, readers = 200, 4
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.go", i)), make([]byte, i), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	var l Lister
	ls, err := l.Lend(fd, dir)
	if err != nil || ls.Len() != files {
		t.Fatalf("%d names, %v", ls.Len(), err)
	}
	ls.SortByName()
	var wg sync.WaitGroup
	for range readers {
		wg.Go(func() {
			for i := range files {
				if e, err := ls.Stat(i); err != nil || e.Size != int64(i) || e.Name != fmt.Sprintf("%03d.go", i) {
					t.Errorf("entry %d is %+v, %v", i, e, err)
					return
				}
			}
		})
	}
	wg.Wait()
}
