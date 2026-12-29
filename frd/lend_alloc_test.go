//go:build !race && (darwin || linux || windows)

package frd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Once a Lister has listed and sorted a directory, lending it again, asking
// for every stamp and sorting allocate nothing, whatever its size.
func TestLendAllocatesNothingOnceWarm(t *testing.T) {
	for _, c := range []struct {
		files int
		name  string // what every name begins with
	}{{0, ""}, {3, ""}, {20, ""}, {5000, ""}, {20000, ""}, {5000, strings.Repeat("long", 45)}} {
		files := c.files
		dir := t.TempDir()
		for i := range files {
			if err := os.WriteFile(filepath.Join(dir, c.name+"file"+strconv.Itoa(i*7919)+".go"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, names := range []bool{false, true} {
			fd := openRaw(t, dir)
			l := Lister{Names: names, Rewind: true}
			list := func() {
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
			}
			// One listing at a time, each after one that is not counted: an
			// average over more rounds a single allocation down to none.
			for i := range 2 {
				if allocs := testing.AllocsPerRun(1, list); allocs != 0 {
					t.Errorf("%d files like %.8q, names %v, round %d: %v allocations a listing, want 0", files, c.name, names, i, allocs)
				}
			}
			mustCloseRaw(t, fd)
		}
	}
}
