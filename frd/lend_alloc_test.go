//go:build !race && (darwin || linux || windows)

package frd

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
)

// Once a Lister has listed and sorted a directory, lending it again, asking
// for every stamp and sorting allocate nothing, whatever its size.
func TestLendAllocatesNothingOnceWarm(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1)) // a collection allocates for itself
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
			list := func(l *Lister) {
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
			// The second listing and the third of a new Lister, counted as one, and
			// the least of ten such: what a listing allocates, each time or every
			// second, is in all of them, and what the runtime does for itself
			// meanwhile, for a thread or a timer, is not.
			least := math.Inf(1)
			for i := 0; i < 10 && least != 0; i++ {
				l, calls := Lister{Names: names, Rewind: true}, 0
				least = min(least, testing.AllocsPerRun(1, func() { // it calls once before it counts
					calls++
					for range calls {
						list(&l)
					}
				}))
			}
			if least != 0 {
				t.Errorf("%d files like %.8q, names %v: %v allocations in two listings, want 0", files, c.name, names, least)
			}
			mustCloseRaw(t, fd)
		}
	}
}

// A tree has its large directories among its small ones: what a large listing
// made is there for the next, whatever was listed between the two.
func TestLendAllocatesNothingWhereLargeAndSmallTakeTurns(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	large, small := t.TempDir(), t.TempDir()
	for i := range 5000 {
		if err := os.WriteFile(filepath.Join(large, "an-ordinary-name"+strconv.Itoa(i*7919)+".go"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(small, "a"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	many, few := openRaw(t, large), openRaw(t, small)
	defer mustCloseRaw(t, many)
	defer mustCloseRaw(t, few)
	for _, names := range []bool{false, true} {
		l := Lister{Names: names, Rewind: true}
		round := func() {
			for i := range 10 {
				fd, want := few, 1
				if i == 0 {
					fd, want = many, 5000
				}
				ls, err := l.Lend(fd, "")
				if err != nil || ls.Len() != want {
					t.Fatalf("%d names, %v; want %d", ls.Len(), err, want)
				}
				ls.SortByName()
			}
		}
		round()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range 10 {
			round()
		}
		runtime.ReadMemStats(&after)
		if made := after.TotalAlloc - before.TotalAlloc; made > textKept { // below it is the runtime's own
			t.Errorf("names %v: ten rounds of a large and nine small directories allocate %d bytes, want none", names, made)
		}
	}
}
