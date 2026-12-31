package frd

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// "B" sorts before "a" in bytes but after it case-insensitively, as NTFS lists
// them; U+FF5E sorts before U+1F642 in UTF-8 but after it in UTF-16.
var sortNames = []string{"b.go", "\U0001F642", "a", "B.go", "～", "_", "A"}

func entriesNamed(names []string) []Entry {
	es := make([]Entry, len(names))
	for i, n := range names {
		es[i] = Entry{Name: n}
	}
	return es
}

func TestSortByNameIsByteOrder(t *testing.T) {
	es := entriesNamed(sortNames)
	SortByName(es)
	var got []string
	for _, e := range es {
		got = append(got, e.Name)
	}
	want := []string{"A", "B.go", "_", "a", "b.go", "～", "\U0001F642"}
	if !slices.Equal(got, want) {
		t.Fatalf("sorted %q, want %q", got, want)
	}
}

func TestCompareNameOrdersByName(t *testing.T) {
	a, b := Entry{Name: "a", Size: 9}, Entry{Name: "b"}
	if CompareName(a, b) >= 0 || CompareName(b, a) <= 0 || CompareName(a, Entry{Name: "a"}) != 0 {
		t.Fatal("CompareName does not order by Name alone")
	}
}

// Also with merges, buffered and split, and through the indices: the merge
// buffer and the index arrays live on the stack.
func TestSortByNameAllocatesNothing(t *testing.T) {
	interleaved := make([]Entry, 1000)
	for i := range interleaved {
		interleaved[i] = Entry{Name: fmt.Sprintf("f%04d", (i%500)*2+i/500)}
	}
	hashed := make([]Entry, 1000)
	for i := range hashed {
		hashed[i] = Entry{Name: fmt.Sprintf("file%04d.go", i)}
	}
	rand.New(rand.NewPCG(5, 6)).Shuffle(len(hashed), func(i, j int) { hashed[i], hashed[j] = hashed[j], hashed[i] })
	for _, orig := range [][]Entry{entriesNamed(sortNames), interleaved, hashed} {
		work := make([]Entry, len(orig))
		if n := testing.AllocsPerRun(20, func() { copy(work, orig); SortByName(work) }); n != 0 {
			t.Fatalf("%d entries: %v allocations per sort", len(orig), n)
		}
	}
}

// SortByName gives what slices.SortStableFunc gives, equal names in their
// first order, on every shape a listing comes in and at every length around
// the block and buffer sizes, so each merge path runs: the trims, the
// buffered merges from either end, both splits and every rotation. The heads
// sorted or descending mislead the sample of the first pairs, and the pairs
// in descending order are not a run a reversal may sort.
func TestSortByNameAgreesWithTheStableSort(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	word := func(alphabet string, n int) string {
		b := make([]byte, 1+rng.IntN(n))
		for i := range b {
			b[i] = alphabet[rng.IntN(len(alphabet))]
		}
		return string(b)
	}
	shuffled := func(n int) []Entry {
		es := make([]Entry, n)
		for i := range es {
			es[i] = Entry{Name: fmt.Sprintf("file%04d.go", i)}
		}
		rng.Shuffle(n, func(i, j int) { es[i], es[j] = es[j], es[i] })
		return es
	}
	// A slice, not a map, so the seeded source draws the same names every run.
	shapes := []struct {
		name string
		gen  func(n int) []Entry
	}{
		{"random", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: word("abcdefgh", 6)}
			}
			return es
		}},
		{"few names", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: word("ab", 2)}
			}
			return es
		}},
		{"NTFS order", func(n int) []Entry { // case-insensitive, which byte order breaks
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: word("aAbB_cC.", 8)}
			}
			slices.SortStableFunc(es, func(a, b Entry) int { return strings.Compare(strings.ToUpper(a.Name), strings.ToUpper(b.Name)) })
			return es
		}},
		{"sorted", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("f%06d", i)}
			}
			return es
		}},
		{"reversed", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("f%06d", n-i)}
			}
			return es
		}},
		{"two interleaved runs", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("f%06d", (i%(n/2+1))*2+i/(n/2+1))}
			}
			return es
		}},
		{"one name", func(n int) []Entry { return slices.Repeat([]Entry{{Name: "same"}}, n) }},
		{"hash order", shuffled},
		{"sorted head", func(n int) []Entry {
			es := shuffled(n)
			slices.SortFunc(es[:min(n, 64)], CompareName)
			return es
		}},
		{"descending head", func(n int) []Entry {
			es := shuffled(n)
			slices.SortFunc(es[:min(n, 64)], func(a, b Entry) int { return CompareName(b, a) })
			return es
		}},
		{"reversed pairs", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				es[i] = Entry{Name: fmt.Sprintf("f%06d", (n-1-i)/2)}
			}
			return es
		}},
		{"descending, then pairs", func(n int) []Entry { // the sample is strictly descending
			es := make([]Entry, n)
			for i := range es {
				k := i
				if i >= 64 {
					k = 64 + (i-64)/2
				}
				es[i] = Entry{Name: fmt.Sprintf("f%06d", n-k)}
			}
			return es
		}},
		{"descending, one pair in the head", func(n int) []Entry { // entries 10 and 11 are equal
			es := make([]Entry, n)
			for i := range es {
				k := i
				if i > 10 {
					k = i - 1
				}
				es[i] = Entry{Name: fmt.Sprintf("f%06d", n-k)}
			}
			return es
		}},
		{"short and high bytes", func(n int) []Entry {
			es := make([]Entry, n)
			for i := range es {
				b := make([]byte, rng.IntN(13))
				for j := range b {
					b[j] = "a\x80\xffz"[rng.IntN(4)]
				}
				es[i] = Entry{Name: string(b)}
			}
			return es
		}},
	}
	for _, shape := range shapes {
		for _, n := range []int{0, 1, 2, 3, 19, 20, 21, 31, 32, 33, 39, 40, 41, 63, 64, 65, 100, 160, 257, 1000, 1023, 1024, 1025, 5000} {
			es := shape.gen(n)
			for i := range es {
				es[i].Size = int64(i) // tells equal names apart
			}
			want := slices.Clone(es)
			slices.SortStableFunc(want, CompareName)
			SortByName(es)
			if !slices.Equal(es, want) {
				t.Fatalf("%s, %d entries: the order differs from slices.SortStableFunc's", shape.name, n)
			}
		}
	}
}

// Three names cycling go to the index sort, and past indexMax to the merge
// sort: slices.SortFunc reorders equal names at both lengths,
// slices.SortStableFunc does not.
func TestSortByNameIsStable(t *testing.T) {
	names := []string{"c", "a", "b"}
	for _, n := range []int{90, 5000} {
		es := make([]Entry, n)
		for i := range es {
			es[i] = Entry{Name: names[i%3], Size: int64(i)}
		}
		SortByName(es)
		for i := 1; i < len(es); i++ {
			if es[i-1].Name == es[i].Name && es[i-1].Size > es[i].Size {
				t.Fatalf("%d entries: entry %d (size %d) sorted after size %d with the same name", n, i, es[i].Size, es[i-1].Size)
			}
		}
	}
}

// The output is the same whichever sort runs, so only this notices a listing
// that no longer reaches the reversal or the index sort.
func TestSortPathTakesEachListingToItsSort(t *testing.T) {
	named := func(n int, name func(i int) string) []Entry {
		es := make([]Entry, n)
		for i := range es {
			es[i] = Entry{Name: name(i)}
		}
		return es
	}
	reversed := func(n int) []Entry { return named(n, func(i int) string { return fmt.Sprintf("f%06d", n-i) }) }
	rng := rand.New(rand.NewPCG(7, 8))
	shuffled := func(n int) []Entry {
		es := named(n, func(i int) string { return fmt.Sprintf("f%06d", i) })
		rng.Shuffle(n, func(i, j int) { es[i], es[j] = es[j], es[i] })
		return es
	}
	descendingHead := shuffled(100)
	slices.SortFunc(descendingHead[:64], func(a, b Entry) int { return CompareName(b, a) })
	three := []string{"c", "a", "b"}
	// descents is a sorted listing with k adjacent swaps, each one descent,
	// all inside the sample.
	descents := func(k int) []Entry {
		es := named(100, func(i int) string { return fmt.Sprintf("f%06d", i) })
		for j := range k {
			es[4*j], es[4*j+1] = es[4*j+1], es[4*j]
		}
		return es
	}
	tests := []struct {
		name    string
		entries []Entry
		want    sortKind
	}{
		{"empty", nil, mergePath},
		{"63 reversed", reversed(63), mergePath},
		{"64 reversed", reversed(64), reversePath},
		{"1024 reversed", reversed(1024), reversePath},
		{"1025 reversed", reversed(1025), mergePath},
		{"1000 shuffled", shuffled(1000), indexPath},
		{"1000 sorted", named(1000, func(i int) string { return fmt.Sprintf("f%06d", i) }), mergePath},
		{"7 descents", descents(7), mergePath},
		{"8 descents", descents(8), indexPath},
		{"a descending head, then shuffled", descendingHead, indexPath},
		{"three names cycling", named(90, func(i int) string { return three[i%3] }), indexPath},
	}
	kinds := [...]string{mergePath: "mergePath", reversePath: "reversePath", indexPath: "indexPath"}
	for _, tt := range tests {
		if got := sortPath(tt.entries); got != tt.want {
			t.Errorf("%s: sortPath = %s, want %s", tt.name, kinds[got], kinds[tt.want])
		}
	}
}
