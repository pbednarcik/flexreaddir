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
