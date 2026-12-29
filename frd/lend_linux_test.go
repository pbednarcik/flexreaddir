package frd

import (
	"slices"
	"testing"
)

// statAsks is whether a Listing's Stat asks the kernel.
const statAsks = true

// lentBlockIsItsOwn is whether the call named leaves lent names alone here.
func lentBlockIsItsOwn(string) bool { return false }

// The stat asked one entry at a time falls back as the listing's does.
func TestALentStatWithoutStatxIsAppendHandles(t *testing.T) {
	dir := listerTree(t)
	entries, _ := both(t, dir, false)
	noStatx.Store(true)
	t.Cleanup(func() { noStatx.Store(false) })
	if _, lent := both(t, dir, false); !slices.Equal(lent, entries) {
		t.Errorf("without statx %+v, want %+v", lent, entries)
	}
}
