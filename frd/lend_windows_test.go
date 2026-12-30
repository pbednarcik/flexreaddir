package frd

import (
	"fmt"
	"os"
	"os/exec"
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

// attributesTree is a directory of every kind of entry a record tells apart.
func attributesTree(t *testing.T) string {
	t.Helper()
	dir := mixedTree(t)
	for name, attrs := range map[string]uint32{
		"read-only": windows.FILE_ATTRIBUTE_READONLY,
		"hidden":    windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM,
		"offline":   windows.FILE_ATTRIBUTE_OFFLINE,
		"unindexed": windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED,
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetFileAttributes(p, attrs); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_NORMAL) })
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "junction"), filepath.Join(dir, ".git")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.Symlink("nothing", filepath.Join(dir, "dangling")); err != nil {
		t.Logf("no symlink: %v", err)
	}
	return dir
}

// osAttributes is what os.Lstat tells of each entry of dir.
func osAttributes(t *testing.T, dir string) map[string]syscall.Win32FileAttributeData {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]syscall.Win32FileAttributeData{}
	for _, de := range des {
		info, err := os.Lstat(filepath.Join(dir, de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		all[de.Name()] = *info.Sys().(*syscall.Win32FileAttributeData)
	}
	return all
}

func TestAttributesAreWhatLstatTells(t *testing.T) {
	dir := attributesTree(t)
	want := osAttributes(t, dir)
	tags := map[string]uint32{"junction": tagMountPoint, "dangling": tagSymlink, "link": tagSymlink}
	for _, refused := range []syscall.Errno{0, syscall.Errno(windows.ERROR_INVALID_PARAMETER)} {
		refuseFileIDWith = refused
		t.Cleanup(func() { refuseFileIDWith = 0 })
		for _, names := range []bool{false, true} {
			fd := openRaw(t, dir)
			l := Lister{Names: names, Attributes: true, Rewind: true}
			ls, err := l.Lend(fd, dir)
			if err != nil || ls.Len() != len(want) {
				t.Fatalf("%d entries, %v; want %d", ls.Len(), err, len(want))
			}
			ls.SortByName()
			for i := range ls.Len() {
				name := ls.Name(i)
				data, tag, ok := ls.Attributes(i)
				if !ok || data != want[name] || tag != tags[name] {
					t.Errorf("names %v, %s: %+v, tag %#x, %v; want %+v, %#x", names, name, data, tag, ok, want[name], tags[name])
				}
			}
			_, plain := both(t, dir, names)
			SortByName(plain)
			if got := lentAll(t, ls); !slices.Equal(got, plain) {
				t.Errorf("names %v: with attributes %+v\nwithout %+v", names, got, plain)
			}
			l.Attributes = false
			if ls, err = l.Lend(fd, dir); err != nil {
				t.Fatal(err)
			}
			for i := range ls.Len() {
				if data, tag, ok := ls.Attributes(i); ok || tag != 0 || data != (syscall.Win32FileAttributeData{}) {
					t.Errorf("%s: attributes nobody asked for: %+v", ls.Name(i), data)
				}
			}
			mustCloseRaw(t, fd)
		}
	}
}

// The attributes of every read of a directory larger than one buffer stand
// beside their names, and keeping them allocates nothing once a listing as
// large has been made.
func TestAttributesOfALargeDirectory(t *testing.T) {
	const files = 4000
	dir := t.TempDir()
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d-%s", i, strings.Repeat("n", i%90))), make([]byte, i%7), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fd := openRaw(t, dir)
	defer mustCloseRaw(t, fd)
	l := Lister{Names: true, Attributes: true, Rewind: true}
	allocs := testing.AllocsPerRun(5, func() {
		ls, err := l.Lend(fd, dir)
		if err != nil || ls.Len() != files {
			t.Fatalf("%d entries, %v", ls.Len(), err)
		}
		for i := range ls.Len() {
			var n int
			for _, c := range []byte(ls.Name(i)) {
				if c == '-' {
					break
				}
				n = 10*n + int(c-'0')
			}
			if data, _, ok := ls.Attributes(i); !ok || data.FileSizeLow != uint32(n%7) || data.FileSizeHigh != 0 {
				t.Fatalf("%s has %d bytes, %v; want %d", ls.Name(i), data.FileSizeLow, ok, n%7)
			}
		}
	})
	if allocs > 0 {
		t.Errorf("%v allocations a listing", allocs)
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
