package frd

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestLentNamesSortAsBytesDo(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	random := func(n int, name func(i int) string) []string {
		names := make([]string, n)
		for i := range names {
			names[i] = name(i)
		}
		r.Shuffle(n, func(i, j int) { names[i], names[j] = names[j], names[i] })
		return names
	}
	bytesOf := func(alphabet string, longest int) func(int) string {
		return func(int) string {
			b := make([]byte, 1+r.IntN(longest))
			for i := range b {
				b[i] = alphabet[r.IntN(len(alphabet))]
			}
			return string(b)
		}
	}
	var s lent
	for n := range 200 {
		checkLentSort(t, &s, random(n, func(i int) string { return fmt.Sprintf("file%04d.go", i) }))
		checkLentSort(t, &s, random(n, bytesOf("ab", 20)))       // many alike in a word, many equal
		checkLentSort(t, &s, random(n, bytesOf("a\x00\xff", 9))) // zeros, which a key is padded with
		checkLentSort(t, &s, random(n, func(int) string { return "same" }))
		// One key for many, of names that end within it and longer ones.
		checkLentSort(t, &s, random(n, func(int) string {
			return "ab"[r.IntN(2):][:1] + strings.Repeat("\x00", r.IntN(12)) + "z"[r.IntN(2):]
		}))
	}
	for _, n := range []int{30, 1000, 2000, 5000} {
		names := random(n, func(i int) string { return fmt.Sprintf("a/shared/start/%d", i%(n/2)) })
		checkLentSort(t, &s, names)
		slices.Sort(names)
		checkLentSort(t, &s, names)
		slices.Reverse(names)
		checkLentSort(t, &s, names)
		checkLentSort(t, &s, names[1:]) // falling from its first two, with equal names after them
		checkLentSort(t, &s, slices.Compact(names))
		// Rising by their first eight bytes, which leave groups falling within,
		// after a sort that left other keys behind.
		checkLentSort(t, &s, random(n, func(i int) string { return fmt.Sprint(i) }))
		for i := range names {
			names[i] = fmt.Sprintf("%08d-%08d", i/5, 5-i%5)
		}
		checkLentSort(t, &s, names)
	}
}

// Names in order, as NTFS lists most directories, equal ones among them, are
// left as they came with no pair made; one name out of order anywhere sorts.
func TestNamesInOrderMakeNoPairs(t *testing.T) {
	for _, n := range []int{sortRun + 1, 100, 3000} {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("shared start %06d", i/2)
		}
		var s lent
		checkLentSort(t, &s, names)
		if s.pairs != nil {
			t.Errorf("%d names in order made room for %d pairs", n, cap(s.pairs))
		}
		for _, i := range []int{1, n / 2, n - 1} {
			late := slices.Clone(names)
			late[i] = "a name before all others"
			s = lent{}
			checkLentSort(t, &s, late)
			if s.pairs == nil {
				t.Errorf("%d names, that at %d out of order: no pairs made", n, i)
			}
		}
	}
}

// A few late names among names in order, alone and in groups, equal to others and
// to each other, are set aside and placed, whether one or as many as may be.
func TestFewLateNamesArePlaced(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 2000 {
		n := sortRun + 1 + r.IntN(400)
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("shared start %06d", i/3)
		}
		most := 1 + r.IntN(n/lateShare)
		from := 6 + r.IntN(n-6)
		for i := from; i < min(n, from+most); i++ {
			names[i] = names[r.IntN(from-5)] // less than the one before the group
		}
		var s lent
		checkLentSort(t, &s, names)
	}

	// c_1 and the like come behind cz in the order of NTFS.
	var names []string
	for i := range 40 {
		for j := range 30 {
			names = append(names, fmt.Sprintf("c%02dx%02d", i, j))
		}
		names = append(names, fmt.Sprintf("c%02d_1", i), fmt.Sprintf("c%02d_1", i), fmt.Sprintf("c%02d_0", i))
	}
	checkLentSort(t, &lent{}, names)
}

// Which names are late, and when they are too many to place.
func TestSetLate(t *testing.T) {
	ordered := make([]string, 800)
	for i := range ordered {
		ordered[i] = fmt.Sprintf("name%04d", i)
	}
	with := func(change func(names []string)) []string {
		names := slices.Clone(ordered)
		change(names)
		return names
	}
	group := func(n int) []string {
		return with(func(names []string) {
			for i := range n {
				names[400+i] = fmt.Sprintf("late%04d", i)
			}
		})
	}
	for _, c := range []struct {
		what  string
		names []string
		late  int
		few   bool
	}{
		{"in order", ordered, 0, true},
		{"one late", group(1), 1, true},
		{"as many late as may be", group(800 / lateShare), 800 / lateShare, true},
		{"one more", group(800/lateShare + 1), 0, false},
		{"the greatest first", with(func(names []string) { names[0] = "z" }), 0, false},
		// Few enough of all are late, but the start is in no order.
		{"a start in no order", with(func(names []string) {
			r := rand.New(rand.NewPCG(5, 6))
			r.Shuffle(60, func(i, j int) { names[i], names[j] = names[j], names[i] })
		}), 0, false},
	} {
		text, recs := lentNames(c.names)
		came := slices.Clone(recs)
		var s lent
		late, few := s.setLate(text, recs)
		if len(late) != c.late || few != c.few {
			t.Errorf("%s: %d late, few %v; want %d, %v", c.what, len(late), few, c.late, c.few)
		}
		if !slices.Equal(recs, came) {
			t.Errorf("%s: the entries were moved", c.what)
		}
		checkLentSort(t, &s, c.names)
	}
}

// The input, cut at its line ends, is a listing; the lent sort must give what
// slices.SortStableFunc gives, equal names in their first order.
func FuzzLentSort(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("a.go\nb\n\nb\na.go"))
	var names []string
	for i := range 30 {
		names = append(names, fmt.Sprintf("name%02d", i*17%30))
	}
	f.Add([]byte(strings.Join(names, "\n")))
	slices.Sort(names)
	names[20], names[21] = names[3], names[3]
	f.Add([]byte(strings.Join(names, "\n")))
	f.Add([]byte(strings.Repeat("abcdefgh\x00\nabcdefgh\nabcdefgh\x00\x00\nabcdefghi\n", 5)))
	f.Fuzz(func(t *testing.T, buf []byte) {
		var s lent
		checkLentSort(t, &s, strings.Split(string(buf), "\n"))
	})
}
