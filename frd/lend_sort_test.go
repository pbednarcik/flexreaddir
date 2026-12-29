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
	f.Add([]byte(strings.Repeat("abcdefgh\x00\nabcdefgh\nabcdefgh\x00\x00\nabcdefghi\n", 5)))
	f.Fuzz(func(t *testing.T, buf []byte) {
		var s lent
		checkLentSort(t, &s, strings.Split(string(buf), "\n"))
	})
}
