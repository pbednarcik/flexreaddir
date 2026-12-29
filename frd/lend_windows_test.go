package frd

import (
	"slices"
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
