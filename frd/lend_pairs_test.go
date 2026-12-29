package frd

import (
	"cmp"
	"math/bits"
	"math/rand/v2"
	"slices"
	"testing"
)

// edgePair is the pair that lies on both sides of what a sort is given.
var edgePair = sortPair{key: 0xdeadbeefdeadbeef, rec: numbered(-7)}

// guardedPairs is n pairs with a guard on each side, and the check that both still
// stand.
func guardedPairs(t *testing.T, n int) ([]sortPair, func()) {
	all := make([]sortPair, n+2)
	all[0], all[n+1] = edgePair, edgePair
	return all[1 : n+1 : n+1], func() {
		t.Helper()
		if all[0] != edgePair || all[n+1] != edgePair {
			t.Fatalf("%d pairs: a sort wrote outside what it was given: %x and %x", n, all[0], all[n+1])
		}
	}
}

// numbered is a record that says it came ith, in all its bytes.
func numbered(i int) lentName {
	return lentName{off: uint32(i), size: ^uint16(i), kind: uint8(i >> 8), flags: NameFlags(i)}
}

func byKey(a, b sortPair) int { return cmp.Compare(a.key, b.key) }

// differing is the bits the keys of pairs differ in.
func differing(pairs []sortPair) uint64 {
	m := uint64(0)
	for _, p := range pairs {
		m |= p.key ^ pairs[0].key
	}
	return m
}

// sortsByKey fails unless sort puts pairs in the library's stable order, keys
// that stay equal or become others in the same order, and writes nowhere else.
func sortsByKey(t *testing.T, by string, in []sortPair, sort func(pairs, spare []sortPair)) {
	t.Helper()
	pairs, whole := guardedPairs(t, len(in))
	spare, wholeSpare := guardedPairs(t, len(in))
	copy(pairs, in)
	want := slices.Clone(in)
	slices.SortStableFunc(want, byKey)
	sort(pairs, spare)
	whole()
	wholeSpare()
	for i := range pairs {
		if pairs[i].rec != want[i].rec {
			t.Fatalf("%s, %d pairs: position %d holds the %dth, want the %dth", by, len(in), i, pairs[i].rec.off, want[i].rec.off)
		}
		if i > 0 && byKey(pairs[i-1], pairs[i]) != byKey(want[i-1], want[i]) {
			t.Fatalf("%s, %d pairs: the keys at %d order as %d, want %d", by, len(in), i, byKey(pairs[i-1], pairs[i]), byKey(want[i-1], want[i]))
		}
	}
}

// sortsEachWay holds every way pairs can be sorted to the library's.
func sortsEachWay(t *testing.T, in []sortPair) {
	t.Helper()
	if len(in) == 0 {
		return
	}
	differ := differing(in)
	sortsByKey(t, "by keys", in, func(pairs, spare []sortPair) { sortKeys(pairs, spare, differ) })
	passes := (bits.OnesCount64(differ) + digitBits - 1) / digitBits
	sortsByKey(t, "by digits", in, func(pairs, spare []sortPair) { sortDigits(pairs, spare, differ, passes) })
}

// keyMasks leave keys that differ in every bit, in a few, in one, in none, at
// a word's ends and across its digits.
var keyMasks = []uint64{
	^uint64(0), 0x7f7f7f7f7f7f7f7f, 0x0f0f0f0f0f000000, 0x8000000000000001, 0x1000, 0x7ff, 0xfff, 0x3fffff, 0,
}

func randomPairs(r *rand.Rand, n int, mask uint64) []sortPair {
	base := r.Uint64() &^ mask
	pairs := make([]sortPair, n)
	for i := range pairs {
		pairs[i] = sortPair{key: base | r.Uint64()&mask, rec: numbered(i)}
	}
	return pairs
}

func TestPairsSortByKeyAtEveryLength(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 17))
	for _, mask := range keyMasks {
		for n := range 301 {
			sortsEachWay(t, randomPairs(r, n, mask))
		}
		for _, n := range []int{digits - 1, digits, 2*digits + 1, 9000, 40_000} {
			sortsEachWay(t, randomPairs(r, n, mask))
		}
	}
}

// Four keys of four values, in every order there is, equal ones among them.
func TestFourPairsSortInEveryOrder(t *testing.T) {
	for i := range 256 {
		in := make([]sortPair, 4)
		for j := range in {
			in[j] = sortPair{key: uint64(i >> (2 * j) & 3), rec: numbered(j)}
		}
		sortsByKey(t, "four", in, func(pairs, _ []sortPair) { sortFours(pairs, pairs) })
	}
}

// Two runs of any two lengths merge, equal keys of the first before those of
// the second.
func TestRunsOfAnyLengthsMerge(t *testing.T) {
	r := rand.New(rand.NewPCG(19, 23))
	for _, mask := range []uint64{^uint64(0), 7, 1, 0} {
		for l := range 40 {
			for right := range 40 {
				in := randomPairs(r, l+right, mask)
				slices.SortStableFunc(in[:l], byKey)
				slices.SortStableFunc(in[l:], byKey)
				sortsByKey(t, "merge", in, func(pairs, spare []sortPair) {
					copy(spare, pairs)
					mergePairs(pairs, spare[:l], spare[l:])
				})
			}
		}
	}
}

// A few pairs are placed among many as a merge puts them, the equal ones of
// the many before each.
func TestAFewPairsArePlacedAmongMany(t *testing.T) {
	r := rand.New(rand.NewPCG(53, 59))
	for _, mask := range keyMasks {
		for l := range 130 {
			for few := range 5 {
				in := randomPairs(r, l+few, mask)
				slices.SortStableFunc(in[:l], byKey)
				slices.SortStableFunc(in[l:], byKey)
				sortsByKey(t, "place", in, func(pairs, spare []sortPair) {
					copy(spare, pairs)
					placePairs(pairs, spare[:l], spare[l:])
				})
			}
		}
	}
}

// Packed, a word keeps the mask's bits and no other, in their order.
func TestAPackedWordKeepsTheBitsOfItsMask(t *testing.T) {
	r := rand.New(rand.NewPCG(29, 31))
	for i := range 2000 {
		mask, x := r.Uint64()&r.Uint64()|1<<r.IntN(64), r.Uint64()
		if i < len(keyMasks) {
			mask = keyMasks[i]
		}
		want, at := uint64(0), 0
		for bit := range 64 {
			if mask>>bit&1 != 0 {
				want |= x >> bit & 1 << at
				at++
			}
		}
		p := []sortPair{{key: x, rec: numbered(i)}}
		if packKeys(p, p, mask); p[0] != (sortPair{key: want, rec: numbered(i)}) {
			t.Fatalf("%x packed by %x is %x, want %x", x, mask, p[0], want)
		}
	}
}

// FuzzPairSort holds each way of sorting pairs to the library's, over keys of
// the bits given, more of them than the bytes, so that many are equal.
func FuzzPairSort(f *testing.F) {
	f.Add(uint64(1), ^uint64(0), uint16(300))
	f.Add(uint64(2), uint64(0x0f0f0f), uint16(5000))
	f.Add(uint64(3), uint64(1), uint16(77))
	f.Fuzz(func(t *testing.T, seed, mask uint64, n uint16) {
		sortsEachWay(t, randomPairs(rand.New(rand.NewPCG(seed, 0)), int(n)%10_000, mask))
	})
}

// mergesAsGeneric fails unless mergeRound and mergeFour leave to and return
// what the same merges in Go do, and write nowhere else.
func mergesAsGeneric(t *testing.T, in []sortPair, l, w int) {
	t.Helper()
	n := len(in)
	from, whole := guardedPairs(t, n)
	copy(from, in)
	slices.SortStableFunc(from[:l], byKey)
	slices.SortStableFunc(from[l:], byKey)
	was := slices.Clone(from)
	got, wholeGot := guardedPairs(t, n)
	want, wholeWant := guardedPairs(t, n)
	low, high := mergeRound(&got[0], &from[0], &from[l], l, n-l, w)
	wantLow, wantHigh := mergeRoundGeneric(&want[0], &from[0], &from[l], l, n-l, w)
	if low != wantLow || high != wantHigh || !slices.Equal(got, want) {
		t.Fatalf("%d of %d and %d merged: %d and %d taken from the second to %v, want %d and %d to %v",
			w, l, n-l, low, high, got, wantLow, wantHigh, want)
	}
	if four := n / 4; four > 0 {
		for i := range 4 {
			slices.SortStableFunc(from[i*four:(i+1)*four], byKey)
		}
		copy(was, from)
		clear(got)
		clear(want)
		mergeFour(&got[0], &from[0], four)
		mergeFourGeneric(&want[0], &from[0], four)
		if !slices.Equal(got, want) {
			t.Fatalf("four runs of %d merged to %v, want %v", four, got, want)
		}
	}
	if !slices.Equal(from, was) {
		t.Fatalf("%d pairs: a merge wrote where it reads", n)
	}
	whole()
	wholeGot()
	wholeWant()
}

func TestTheMergesAgreeWithTheirsInGo(t *testing.T) {
	r := rand.New(rand.NewPCG(37, 41))
	for _, mask := range keyMasks {
		for n := 2; n <= 300; n++ {
			l := 1 + r.IntN(n-1)
			mergesAsGeneric(t, randomPairs(r, n, mask), l, min(l, n-l))
			mergesAsGeneric(t, randomPairs(r, n, mask), l, 1+r.IntN(min(l, n-l)))
			mergesAsGeneric(t, randomPairs(r, n, mask), n/2, n/2)
		}
		mergesAsGeneric(t, randomPairs(r, 4*mergeMost, mask), 2*mergeMost, mergeMost)
	}
}

// No call into a merge takes more pairs than its bound, however long the runs:
// runs past it merge in rounds, and two by two.
func TestAMergeIsBounded(t *testing.T) {
	const most = 4096
	for _, runs := range [][2]int{{3 * most, 4 * most}, {most + 1, 5 * most}} {
		if got := roundOf(runs[0], runs[1]); got != most {
			t.Errorf("a round of runs of %d takes %d pairs from each end, want %d", runs, got, most)
		}
	}
	for w, want := range map[int]bool{4: true, most: true, 2 * most: false} {
		if got := fourAtOnce(4*w, w); got != want {
			t.Errorf("four runs of %d merge in one call: %v, want %v", w, got, want)
		}
	}
	if fourAtOnce(4*most-1, most) {
		t.Error("four runs merge in one call, the last of them short")
	}
	n := 5*mergeMost + 3
	in := randomPairs(rand.New(rand.NewPCG(43, 47)), n, ^uint64(0))
	for _, l := range []int{1, mergeMost, mergeMost + 1, n / 2, n - 1} {
		slices.SortStableFunc(in[:l], byKey)
		slices.SortStableFunc(in[l:], byKey)
		sortsByKey(t, "merge", in, func(pairs, spare []sortPair) {
			copy(spare, pairs)
			mergePairs(pairs, spare[:l], spare[l:])
		})
	}
}

// FuzzMerge holds the merges to those in Go, over keys of the bits given.
func FuzzMerge(f *testing.F) {
	f.Add(uint64(1), ^uint64(0), uint16(300), uint16(7), uint16(3))
	f.Add(uint64(2), uint64(3), uint16(16), uint16(8), uint16(8))
	f.Fuzz(func(t *testing.T, seed, mask uint64, n, l, w uint16) {
		pairs := 2 + int(n)%5000
		left := 1 + int(l)%(pairs-1)
		mergesAsGeneric(t, randomPairs(rand.New(rand.NewPCG(seed, 0)), pairs, mask), left, 1+int(w)%min(left, pairs-left))
	})
}
