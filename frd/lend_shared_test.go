package frd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Several goroutines read the names, types and flags of one Listing at once and each sees what one alone sees.
func TestAListingIsReadByManyAtOnce(t *testing.T) {
	dir := t.TempDir()
	const files = 600
	for i := range files {
		name := filepath.Join(dir, fmt.Sprintf("n%04d", i))
		if i%50 == 0 {
			name += "é"
		}
		var err error
		if i%9 == 0 {
			err = os.Mkdir(name, 0o755)
		} else {
			err = os.WriteFile(name, nil, 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var l Lister
	got, err := l.Lend(f.Fd(), dir)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		name  string
		typ   fs.FileMode
		flags NameFlags
	}
	want := make([]entry, got.Len())
	for i := range want {
		want[i] = entry{strings.Clone(got.Name(i)), got.Type(i), got.Flags(i)}
	}
	if len(want) != files {
		t.Fatalf("%d entries were lent, want %d", len(want), files)
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for round := range 50 {
				for j := range got.Len() {
					i := (j*7 + g + round) % got.Len()
					if e := (entry{got.Name(i), got.Type(i), got.Flags(i)}); e != want[i] {
						t.Errorf("entry %d read beside others is %+v, want %+v", i, e, want[i])
						return
					}
				}
			}
		})
	}
	wg.Wait()
	runtime.KeepAlive(f)
}

// One goroutine asks the kernel about a Listing's entries while others read their names, types and flags, and each
// sees what one alone sees.
func TestAListingIsReadWhileOneAsksItsEntries(t *testing.T) {
	dir := t.TempDir()
	const files = 400
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("n%04d", i)), make([]byte, i%7), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var l Lister
	got, err := l.Lend(f.Fd(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Len() != files {
		t.Fatalf("%d entries were lent, want %d", got.Len(), files)
	}
	names := make([]string, files)
	for i := range names {
		names[i] = strings.Clone(got.Name(i))
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for g := range 4 {
		wg.Go(func() {
			for round := 0; ; round++ {
				select {
				case <-stop:
					return
				default:
				}
				for j := range got.Len() {
					i := (j*7 + g + round) % got.Len()
					if got.Name(i) != names[i] || !got.Type(i).IsRegular() || got.Flags(i) != got.Flags(i) {
						t.Errorf("entry %d read beside a Stat is %q, %v", i, got.Name(i), got.Type(i))
						return
					}
				}
				runtime.Gosched()
			}
		})
	}
	for round := range 5 {
		for i := range got.Len() {
			e, err := got.Stat(i)
			var n int
			_, _ = fmt.Sscanf(names[i], "n%d", &n)
			if err != nil || e.Name != names[i] || e.Size != int64(n%7) {
				t.Fatalf("round %d: the Stat of %s answered %q, %d bytes, %v", round, names[i], e.Name, e.Size, err)
			}
		}
	}
	close(stop)
	wg.Wait()
}
