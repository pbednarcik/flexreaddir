//go:build frdscribble && (darwin || linux || windows)

package frd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Under the tag every call writes over all that was lent, though it finds no
// name to list: the names of a small directory and of a large one, whose memory
// is not the buffer's, and the records a Listing reads them by.
func TestScribbleWritesOverWhatWasLent(t *testing.T) {
	next, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := next.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, files := range []int{1, 5000} {
		dir := t.TempDir()
		for i := range files {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("an-ordinary-name-%d.go", i)), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fd := openRaw(t, dir)
		defer mustCloseRaw(t, fd)
		for _, names := range []bool{false, true} {
			for call, again := range map[string]func(l *Lister) error{
				"Lend":         func(l *Lister) error { _, err := l.Lend(next.Fd(), ""); return err },
				"AppendHandle": func(l *Lister) error { _, err := l.AppendHandle(nil, next.Fd(), ""); return err },
				"AppendDir":    func(l *Lister) error { _, err := l.AppendDir(nil, next); return err },
			} {
				l := Lister{Names: names, Rewind: true}
				ls, err := l.Lend(fd, dir)
				if err != nil || ls.Len() != files {
					t.Fatalf("%d names, %v; want %d", ls.Len(), err, files)
				}
				lent, kept := make([]string, files), make([]string, files)
				for i := range lent {
					lent[i] = ls.Name(i)
					kept[i] = strings.Clone(lent[i])
				}
				if err := again(&l); err != nil {
					t.Fatal(err)
				}
				stayed, read := 0, 0
				for i := range lent {
					if lent[i] == kept[i] {
						stayed++
					}
					if !panics(func() { _ = ls.Name(i) }) {
						read++
					}
				}
				if stayed != 0 || read != 0 {
					t.Errorf("%d files, names %v: after %s %d lent names still read as they did and the Listing answers %d", files, names, call, stayed, read)
				}
			}
		}
	}
}

func panics(f func()) (did bool) {
	defer func() { did = recover() != nil }()
	f()
	return false
}
