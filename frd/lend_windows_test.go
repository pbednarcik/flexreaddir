package frd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// statAsks is whether a Listing's Stat asks the kernel.
const statAsks = false

// lentBlockIsItsOwn is whether the call named leaves lent names alone here.
func lentBlockIsItsOwn(call string) bool { return call == "AppendHandle" }

// A volume without file ids lends by the other class, from the first entry
// where asked.
func TestLendFallsBackAsAppendHandleDoes(t *testing.T) {
	dir := mixedTree(t)
	refuseFileIDWith = syscall.Errno(windows.ERROR_INVALID_PARAMETER)
	t.Cleanup(func() { refuseFileIDWith = 0 })
	entries, lent := both(t, dir, false)
	if !slices.Equal(lent, entries) {
		t.Errorf("lent %+v\nthe entries are %+v", lent, entries)
	}
	for _, e := range lent {
		if e.FileID != 0 {
			t.Errorf("%+v: the other class has no id", e)
		}
	}
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	l := Lister{Rewind: true}
	for range 2 {
		if ls, err := l.Lend(fd, dir); err != nil || !slices.Equal(lentAll(t, ls), entries) {
			t.Errorf("rewound: %d names, %v; want %d", ls.Len(), err, len(entries))
		}
	}
}

// Lend on a volume that has no file ids of its own, over many reads. Set
// FRD_FAT_DIR to a directory on one to run this.
func TestLendListsAFATVolume(t *testing.T) {
	volume := os.Getenv("FRD_FAT_DIR")
	if volume == "" {
		t.Skip("FRD_FAT_DIR is not set")
	}
	dir, err := os.MkdirTemp(volume, "lend")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	const files, dirs = 5000, 20
	for i := range files {
		name := fmt.Sprintf("%d-\u00e9%s", i, strings.Repeat("n", i%60))
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, i%7), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := range dirs {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("d%d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	des, err := os.ReadDir(dir)
	if err != nil || len(des) != files+dirs {
		t.Fatalf("os.ReadDir: %d names, %v; want %d", len(des), err, files+dirs)
	}
	for _, names := range []bool{false, true} {
		entries, lent := both(t, dir, names)
		if len(entries) != files+dirs || !slices.Equal(lent, entries) {
			t.Fatalf("names %v: %d lent, %d listed, or they differ; want %d", names, len(lent), len(entries), files+dirs)
		}
		sorted := slices.Clone(lent)
		SortByName(sorted)
		for i, e := range sorted {
			info, err := des[i].Info()
			if err != nil || e.Name != des[i].Name() || e.Type != des[i].Type() || e.FileID != 0 {
				t.Fatalf("names %v: %+v, os.ReadDir has %s, %v", names, e, des[i], err)
			}
			if !names && e.Type.IsRegular() && e.Size != info.Size() {
				t.Fatalf("%s: %d bytes, want %d", e.Name, e.Size, info.Size())
			}
		}
		fd := openRaw(t, dir)
		l := Lister{Names: names, Rewind: true}
		for i := range 2 {
			if ls, err := l.Lend(fd, dir); err != nil || !slices.Equal(lentAll(t, ls), entries) {
				t.Errorf("names %v, listing %d of one Lister: %d names, %v", names, i, ls.Len(), err)
			}
		}
		mustCloseRaw(t, fd)
	}
}
