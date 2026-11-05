package frd

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Names around the eight-byte word: shorter, equal in the word and differing
// after it, a prefix of another, and bytes above 0x7f, which a signed
// comparison would put first.
func TestLessNameAgreesWithStringsCompare(t *testing.T) {
	names := []string{"", "a", "abcdefg", "abcdefgh", "abcdefgh1", "abcdefgi", "abcdefg\xff", "abcdefgh\x00", "zzzzzzzz", "\xff", "\x80abcdefg", "file0001.go", "file0001.gp", "file0001.go~"}
	for _, a := range names {
		for _, b := range names {
			if got, want := lessName(a, b), strings.Compare(a, b) < 0; got != want {
				t.Errorf("lessName(%q, %q) = %v, want %v", a, b, got, want)
			}
		}
	}
}

// indexSort gives what slices.SortStableFunc gives, equal names in their
// first order, at lengths around the insertion block and up to indexMax.
func TestIndexSortAgreesWithTheStableSort(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	word := func(alphabet string, n int) string {
		b := make([]byte, 1+rng.IntN(n))
		for i := range b {
			b[i] = alphabet[rng.IntN(len(alphabet))]
		}
		return string(b)
	}
	// A slice, not a map, so the seeded source draws the same names every run.
	shapes := []struct {
		name string
		gen  func(n int) []Entry
	}{
		{"random", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("file%04d.go", i)}
			}
			rng.Shuffle(n, func(i, j int) { es[i], es[j] = es[j], es[i] })
			return es
		}},
		{"few names", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: word("ab", 2)}
			}
			return es
		}},
		{"sorted", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("file%04d.go", i)}
			}
			return es
		}},
		{"reversed", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("file%04d.go", n-i)}
			}
			return es
		}},
	}
	for _, shape := range shapes {
		for _, n := range []int{0, 1, 2, 15, 16, 17, 31, 32, 33, 100, 513, 1023, 1024} {
			es := shape.gen(n)
			for i := range es {
				es[i].Size = int64(i) // tells equal names apart
			}
			want := slices.Clone(es)
			slices.SortStableFunc(want, CompareName)
			indexSort(es)
			if !slices.Equal(es, want) {
				t.Fatalf("%s, %d entries: the order differs from slices.SortStableFunc's", shape.name, n)
			}
		}
	}
}

// The index arrays live on the stack.
func TestIndexSortAllocatesNothing(t *testing.T) {
	orig := make([]Entry, 1000)
	for i := range orig {
		orig[i] = Entry{Name: fmt.Sprintf("file%04d.go", i)}
	}
	rand.New(rand.NewPCG(3, 4)).Shuffle(len(orig), func(i, j int) { orig[i], orig[j] = orig[j], orig[i] })
	work := make([]Entry, len(orig))
	if n := testing.AllocsPerRun(20, func() { copy(work, orig); indexSort(work) }); n != 0 {
		t.Fatalf("%v allocations per sort", n)
	}
}
