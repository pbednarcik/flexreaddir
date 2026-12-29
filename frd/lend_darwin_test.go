package frd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
// is what AppendHandle lists.
func TestLendOnOtherVolumesIsAppendHandles(t *testing.T) {
	for _, format := range []string{"HFS+", "MS-DOS"} {
		t.Run(format, func(t *testing.T) {
			dir := filepath.Join(mountedImage(t, format), "sub") // FAT's root holds few names
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			const files = 60
			makeFiles(t, dir, files, variedName)
			for _, names := range []bool{false, true} {
				entries, lent := both(t, dir, names)
				if len(entries) < files || !slices.Equal(lent, entries) {
					t.Errorf("names %v: %d names lent, %d listed, or they differ", names, len(lent), len(entries))
				}
			}
		})
	}
}
