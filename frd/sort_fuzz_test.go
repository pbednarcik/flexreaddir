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
	// Two listings just past dispatchMin reach the reversal and the index sort.
	// Seeds stay short: the fuzzer minimises every new input for up to a
	// minute and runs nothing else meanwhile, and a long seed's offspring took
	// the whole run.
	desc := make([]string, 70)
	for i := range desc {
		desc[i] = fmt.Sprintf("f%02d", len(desc)-1-i)
	}
	f.Add([]byte(strings.Join(desc, "\x00")))
	mixed := slices.Clone(desc)
	for i := range mixed {
		j := (i * 37) % len(mixed)
		mixed[i], mixed[j] = mixed[j], mixed[i]
	}
	f.Add([]byte(strings.Join(mixed, "\x00")))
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
