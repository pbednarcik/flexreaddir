package frd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The input, cut at its zero bytes, is a listing; SortByName must give what
// slices.SortStableFunc gives, equal names in their first order.
func FuzzSortByName(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("a.go"))
	desc := make([]string, 200)
	for i := range desc {
		desc[i] = fmt.Sprintf("file%04d.go", len(desc)-1-i)
	}
	f.Add([]byte(strings.Join(desc, "\x00")))
	f.Fuzz(func(t *testing.T, buf []byte) {
		names := strings.Split(string(buf), "\x00")
		es := make([]Entry, len(names))
		for i, name := range names {
			es[i] = Entry{Name: name, Size: int64(i)}
		}
		want := slices.Clone(es)
		slices.SortStableFunc(want, CompareName)
		SortByName(es)
		if !slices.Equal(es, want) {
			t.Fatalf("%d entries: the order differs from slices.SortStableFunc's", len(es))
		}
	})
}
