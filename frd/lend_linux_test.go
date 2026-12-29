package frd

import (
	"errors"
	"io/fs"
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

// A directory's name may be one its Lister lent: Stat's error names the
// directory though the names of the listing lie where that name lay.
func TestALentStatsErrorNamesADirectoryTheListerLent(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "subdirectory", "gone.go")
	if err := os.Mkdir(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	above, sub := openRaw(t, root), openRaw(t, filepath.Dir(file))
	defer mustCloseRaw(t, above)
	defer mustCloseRaw(t, sub)
	var l Lister
	ls, err := l.Lend(above, root)
	if err != nil || ls.Len() != 1 {
		t.Fatalf("%d names, %v", ls.Len(), err)
	}
	ls, err = l.Lend(sub, ls.Name(0))
	if err != nil || ls.Len() != 1 {
		t.Fatalf("%d names, %v", ls.Len(), err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	_, err = ls.Stat(0)
	if pe, ok := errors.AsType[*os.PathError](err); !ok || pe.Path != "subdirectory/gone.go" {
		t.Errorf("Stat says %v, want an error naming subdirectory/gone.go", err)
	}
}

// A directory that may be read but not searched is lent whole, and each file's
// Stat meets what AppendHandle fails with.
func TestLendOfADirectoryThatMayNotBeSearched(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root searches every directory")
	}
	dir := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	l := Lister{Rewind: true}
	if _, err := l.AppendHandle(nil, fd, dir); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("AppendHandle: %v, want a permission error", err)
	}
	ls, err := l.Lend(fd, dir)
	if err != nil || ls.Len() != 1 || ls.Name(0) != "a" {
		t.Fatalf("Lend: %d names, %v", ls.Len(), err)
	}
	if _, err := ls.Stat(0); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Stat: %v, want a permission error", err)
	}
}
