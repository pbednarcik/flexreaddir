package frd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// statAsks is whether a Listing's Stat asks the kernel.
const statAsks = true

// lentBlockIsItsOwn is whether the call named leaves lent names alone here.
func lentBlockIsItsOwn(string) bool { return false }

// The stat asked one entry at a time falls back as the listing's does.
func TestALentStatWithoutStatxIsAppendHandles(t *testing.T) {
	dir := listerTree(t)
	entries, _ := both(t, dir, false)
	noStatx.Store(true)
	t.Cleanup(func() { noStatx.Store(false) })
	if _, lent := both(t, dir, false); !slices.Equal(lent, entries) {
		t.Errorf("without statx %+v, want %+v", lent, entries)
	}
}

// An error is the caller's to keep: the next listing changes no path in it,
// whatever name the directory was lent under.
func TestALentStatsErrorKeepsItsPath(t *testing.T) {
	for _, under := range []string{"", ".", "some/where"} {
		dir := t.TempDir()
		name := filepath.Join(dir, "gone.go")
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		fd := openRaw(t, dir)
		l := Lister{Rewind: true}
		ls, err := l.Lend(fd, under)
		if err != nil || ls.Len() != 1 {
			t.Fatalf("%d names, %v", ls.Len(), err)
		}
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
		_, err = ls.Stat(0)
		want := filepath.Join(under, "gone.go")
		if err := os.WriteFile(filepath.Join(dir, "XXXXXXX"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if ls, err := l.Lend(fd, under); err != nil || ls.Len() != 1 || ls.Name(0) != "XXXXXXX" {
			t.Fatalf("%d names, %v", ls.Len(), err)
		}
		mustCloseRaw(t, fd)
		if pe, ok := errors.AsType[*os.PathError](err); !ok || pe.Path != want {
			t.Errorf("under %q the kept error is %v, want one naming %q", under, err, want)
		}
	}
}
