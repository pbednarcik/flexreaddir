package frd

import (
	"math/bits"
	"unsafe"
)

// sortPair is an entry behind a key, eight bytes of its name ordered as the
// name's bytes are. No function here looks at the entry.
type sortPair struct {
	key uint64
	rec lentName
}

// digitBits is the bits of a key one pass of sortDigits orders by, and digits
// how many ways they fall.
const (
	digitBits = 11
	digits    = 1 << digitBits
)

// sortKeys orders pairs by key, equal keys as they came, with spare, as long,
// for its passes. The keys differ in the bits of differ alone, and may come
// back as other keys in the same order. The digits are for many pairs that
// differ in few bits: the passes, the packing before them and the counts each
// takes are weighed against the merges they save.
func sortKeys(pairs, spare []sortPair, differ uint64) {
	n := len(pairs)
	passes, merges := (bits.OnesCount64(differ)+digitBits-1)/digitBits, bits.Len(uint(n-1)/4)
	if n >= digits && 2*passes+4 <= merges {
		sortDigits(pairs, spare, differ, passes)
		return
	}
	// from is where the runs go so that the last merge ends in pairs.
	from, to := pairs, spare
	for w := 4; w < n; w *= 2 {
		from, to = to, from
	}
	sortFours(from, pairs)
	for w := 4; w < n; w *= 2 {
		mergePairRuns(to, from, w)
		from, to = to, from
	}
}

// sortDigits is sortKeys by the digits of the keys, the last first, once they
// are packed to the bits they differ in.
func sortDigits(pairs, spare []sortPair, differ uint64, passes int) {
	from, to := pairs, spare
	if passes%2 != 0 {
		from, to = spare, pairs
	}
	packKeys(from, pairs, differ)
	var next [digits]uint32
	for pass := range passes {
		shift := pass * digitBits & 63
		clear(next[:])
		for i := range from {
			next[from[i].key>>shift%digits]++
		}
		at := uint32(0)
		for i := range next {
			next[i], at = at, at+next[i]
		}
		for _, x := range from {
			d := x.key >> shift % digits
			to[next[d]] = x
			next[d]++
		}
		from, to = to, from
	}
}

// packKeys copies from to to, of each key only the bits mask has, packed to its
// low end in their order. A bit goes down by the zeros below it in the mask, one
// binary digit of their number a step: moves[i] are those that go down by 1<<i,
// found by odd, which marks the bits above an odd number of the zeros left.
func packKeys(to, from []sortPair, mask uint64) {
	left, zeros := mask, ^mask<<1
	var moves [6]uint64
	for i := range moves {
		odd := zeros
		for s := 1; s < 64; s *= 2 {
			odd ^= odd << s
		}
		moves[i] = odd & left
		left = left ^ moves[i] | moves[i]>>(1<<i)
		zeros &^= odd
	}
	m0, m1, m2, m3, m4, m5 := moves[0], moves[1], moves[2], moves[3], moves[4], moves[5]
	for i, p := range from {
		x := p.key & mask
		x = x&^m0 | x&m0>>1
		x = x&^m1 | x&m1>>2
		x = x&^m2 | x&m2>>4
		x = x&^m3 | x&m3>>8
		x = x&^m4 | x&m4>>16
		x = x&^m5 | x&m5>>32
		to[i] = sortPair{key: x, rec: p.rec}
	}
}

// sortFours orders each four of from by key into to, which may be from, and
// the fewer left at the end.
func sortFours(to, from []sortPair) {
	i := 0
	for ; i+4 <= len(from); i += 4 {
		sortFour((*[4]sortPair)(to[i:]), (*[4]sortPair)(from[i:]))
	}
	copy(to[i:], from[i:])
	for run := to[i:]; i < len(to); i++ {
		for j := i % 4; j > 0 && run[j-1].key > run[j].key; j-- {
			run[j], run[j-1] = run[j-1], run[j]
		}
	}
}

// sortFour orders two and two, takes the least and the greatest of the four
// from their ends, and orders the two left. What goes where is worked out, not
// branched on, and of equal keys the one that came first stays first.
func sortFour(to, from *[4]sortPair) {
	i, j := 0, 2 // the lesser of each two
	if from[1].key < from[0].key {
		i = 1
	}
	if from[3].key < from[2].key {
		j = 3
	}
	a, b, c, d := from[i&3], from[(1-i)&3], from[j&3], from[(5-j)&3]
	low, high := c.key < a.key, d.key < b.key
	least, x, y, most := a, b, c, d
	if high {
		x = c
	}
	if low {
		least, x, y = c, a, b
	}
	if high {
		y, most = d, b
	}
	swap := y.key < x.key
	p, q := x, y
	if swap {
		p, q = y, x
	}
	to[0], to[1], to[2], to[3] = least, p, q, most
}

// mergeMost bounds the pairs one call of mergeRound or mergeFour takes from an
// end of its runs: nothing preempts assembly, so a collection or another
// goroutine waits for the call to end.
const mergeMost = 4096

// roundOf is how many pairs a round takes from each end of runs of l and r.
func roundOf(l, r int) int { return min(l, r, mergeMost) }

// fourAtOnce reports whether n pairs begin with four whole runs of w that one
// call of mergeFour may take.
func fourAtOnce(n, w int) bool { return n >= 4*w && w <= mergeMost }

// mergePairRuns merges from's runs of w pairs two by two into to, four at once
// where none are in order already, and a short one at the end by placing its
// pairs.
func mergePairRuns(to, from []sortPair, w int) {
	for len(from) > 0 {
		n := min(4*w, len(from))
		if fourAtOnce(n, w) && from[w-1].key > from[w].key && from[3*w-1].key > from[3*w].key {
			mergeFour(&to[:n][0], &from[0], w)
		} else {
			n = min(2*w, n)
			l, r := from[:min(w, n)], from[min(w, n):n]
			if len(r) <= w/placeLeast {
				placePairs(to[:n], l, r)
			} else {
				mergePairs(to[:n], l, r)
			}
		}
		to, from = to[n:], from[n:]
	}
}

// placeLeast is how many times longer than a last run the one before it is for
// the last one's pairs to be placed in it: the rounds of mergePairs take as few
// from each end as the shorter run has, so there they would be many.
const placeLeast = 64

// placePairs merges l and a much shorter r into to, r's pairs from the last on:
// each goes behind the pairs of l that are not greater, and l's behind it are
// copied.
func placePairs(to, l, r []sortPair) {
	for i := len(r) - 1; i >= 0; i-- {
		at, n := 0, len(l)
		for at < n {
			mid := int(uint(at+n) >> 1)
			if l[mid].key <= r[i].key {
				at = mid + 1
			} else {
				n = mid
			}
		}
		copy(to[at+i+1:], l[at:])
		to[at+i] = r[i]
		l = l[:at]
	}
	copy(to, l)
}

// mergePairs merges l and r into to from both ends at once: as many pairs from
// each end as the shorter run has, so neither end can run past a run, then
// again what is left between them; two runs of one length take one round. What
// is in order is copied, so a listing that comes sorted costs no merge.
func mergePairs(to, l, r []sortPair) {
	for len(l) > 0 && len(r) > 0 && l[len(l)-1].key > r[0].key {
		w := roundOf(len(l), len(r))
		low, high := mergeRound(&to[0], &l[0], &r[0], len(l), len(r), w)
		l, r, to = l[w-low:len(l)-w+high], r[low:len(r)-high], to[w:len(to)-w]
	}
	copy(to[copy(to, l):], r)
}

// mergeRoundGeneric takes the w least pairs and the w greatest of the runs l
// and r, of ln and rn pairs and neither shorter than w, to the ends of to, and
// returns how many of each came from r. Which pair is taken is worked out, not
// branched on: it is a coin's toss, which no processor foresees.
func mergeRoundGeneric(to, l, r *sortPair, ln, rn, w int) (low, high int) {
	ls, rs, ts := unsafe.Slice(l, ln), unsafe.Slice(r, rn), unsafe.Slice(to, ln+rn)
	for k := range w {
		x, y := ls[k-low], rs[low]
		right := 0
		if y.key < x.key {
			right = 1
		}
		if right != 0 {
			x = y
		}
		ts[k] = x
		low += right

		x, y = ls[ln-1-k+high], rs[rn-1-high]
		left := 0
		if y.key < x.key {
			left = 1
		}
		if left == 0 {
			x = y
		}
		ts[ln+rn-1-k] = x
		high += 1 - left
	}
	return low, high
}

// mergeFourGeneric merges four runs of w pairs, one behind the other at from,
// two by two into to.
func mergeFourGeneric(to, from *sortPair, w int) {
	t, f := unsafe.Slice(to, 4*w), unsafe.Slice(from, 4*w)
	mergeRoundGeneric(&t[0], &f[0], &f[w], w, w, w)
	mergeRoundGeneric(&t[2*w], &f[2*w], &f[3*w], w, w, w)
}
