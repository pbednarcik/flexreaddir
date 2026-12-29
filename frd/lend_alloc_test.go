//go:build !race && (darwin || linux || windows)

package frd

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// Once a Lister has listed and sorted a directory, lending it again, asking
// for every stamp and sorting allocate nothing, whatever its size.
func TestLendAllocatesNothingOnceWarm(t *testing.T) {
	for _, files := range []int{0, 3, 20, 5000} {
		dir := t.TempDir()
		for i := range files {
			if err := os.WriteFile(filepath.Join(dir, "file"+strconv.Itoa(i*7919)+".go"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, names := range []bool{false, true} {
			fd := openRaw(t, dir)
			l := Lister{Names: names, Rewind: true}
			allocs := testing.AllocsPerRun(10, func() {
				ls, err := l.Lend(fd, dir)
				if err != nil || ls.Len() != files {
					t.Fatalf("%d names, %v; want %d", ls.Len(), err, files)
				}
				ls.SortByName()
				for i := range ls.Len() {
					if _, err := ls.Stat(i); err != nil {
						t.Fatal(err)
					}
				}
			})
			mustCloseRaw(t, fd)
			if allocs != 0 {
				t.Errorf("%d files, names %v: %v allocations a listing, want 0", files, names, allocs)
			}
		}
	}
}
