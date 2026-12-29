package frd

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// sortRun is the length an insertion sorts: the runs of keys the merges begin
// with, and a listing no longer than one, whose keys would go through the same
// insertion and cost two readings of each name before it.
const sortRun = 12

// sortPair is an entry behind a key, eight bytes of its name ordered as the
// name's bytes are.
type sortPair struct {
	key uint64
	rec lentName
}

// sort orders recs by the bytes of their names in text, equal names as they
// came: by key, so that a compare reads two words and no name.
func (s *lent) sort(text []byte, recs []lentName) {
	n := len(recs)
	if n <= sortRun {
		for i := 1; i < n; i++ {
			r := recs[i]
			name := r.in(text)
			j := i
			for j > 0 && recs[j-1].in(text) > name {
				recs[j] = recs[j-1]
				j--
			}
			recs[j] = r
		}
		return
	}
	if cap(s.pairs) < 2*n {
		s.pairs = make([]sortPair, max(2*n, min(2*cap(s.pairs), pairsKept)))
	}
	pairs := s.pairs[:n]
	for i, r := range recs {
		pairs[i].rec = r
	}
	sortPairs(text, pairs, s.pairs[n:2*n], 0)
	for i := range recs {
		recs[i] = pairs[i].rec
	}
}

// sortPairs orders pairs by their names, all alike in their first skip bytes,
// with spare for its merges: by the eight bytes past what they all share,
// then each group those left tied by what follows them.
func sortPairs(text []byte, pairs, spare []sortPair, skip int) {
	skip = sharedStart(text, pairs, skip)
	from, to := pairs, spare[:len(pairs)]
	for w := sortRun; w < len(pairs); w *= 2 {
		from, to = to, from
	}
	// from is where the keys start so that the last merge ends in pairs.
	for i := range pairs {
		r := pairs[i].rec
		from[i] = sortPair{key: sortKey(text, r, skip), rec: r}
	}
	if !inOrder(pairs, from) {
		sortPairRuns(from)
		for w := sortRun; w < len(pairs); w *= 2 {
			mergePairRuns(to, from, w)
			from, to = to, from
		}
	}
	for lo := 0; lo < len(pairs); {
		hi := lo + 1
		for hi < len(pairs) && pairs[hi].key == pairs[lo].key {
			hi++
		}
		if hi-lo > 1 {
			sortTied(text, pairs[lo:hi], spare, skip)
		}
		lo = hi
	}
}

// inOrder copies from to pairs in order and reports true where from comes in
// order, as NTFS lists, or in strictly falling order, as tmpfs does. A hash
// order shows itself within a few pairs.
func inOrder(pairs, from []sortPair) bool {
	n := len(from)
	i := 1
	if from[0].key <= from[1].key {
		for i < n && from[i-1].key <= from[i].key {
			i++
		}
		if i == n {
			copy(pairs, from)
		}
		return i == n
	}
	for i < n && from[i-1].key > from[i].key {
		i++
	}
	if i == n {
		copy(pairs, from)
		slices.Reverse(pairs)
	}
	return i == n
}

// sortTied orders pairs whose names are alike in skip bytes and in their keys,
// the eight after those. A name that ends within its key is the start of every
// longer one, and differs from another that does only in the zeros a key is
// padded with: those come first, the shorter before.
func sortTied(text []byte, pairs, spare []sortPair, skip int) {
	if len(pairs) <= sortRun {
		for i := 1; i < len(pairs); i++ {
			p := pairs[i]
			name := p.rec.in(text)[skip:]
			j := i
			for j > 0 && pairs[j-1].rec.in(text)[skip:] > name {
				pairs[j] = pairs[j-1]
				j--
			}
			pairs[j] = p
		}
		return
	}
	skip += 8
	ended, longer := 0, spare[:0]
	for _, p := range pairs {
		if int(p.rec.size) > skip {
			longer = append(longer, p)
			continue
		}
		pairs[ended] = p
		ended++
	}
	copy(pairs[ended:], longer)
	slices.SortStableFunc(pairs[:ended], func(a, b sortPair) int {
		return int(a.rec.size) - int(b.rec.size)
	})
	if len(longer) > 1 {
		sortPairs(text, pairs[ended:], spare, skip)
	}
}

// sharedStart is how many bytes the names of pairs all start with, of which
// skip are known.
func sharedStart(text []byte, pairs []sortPair, skip int) int {
	le := binary.LittleEndian
	first := pairs[0].rec
	n := int(first.size)
	for i := 1; i < len(pairs) && n > skip; i++ {
		r := pairs[i].rec
		n = min(n, int(r.size))
		for at := skip; at < n; at += 8 {
			if x := le.Uint64(text[int(first.off)+at:]) ^ le.Uint64(text[int(r.off)+at:]); x != 0 {
				n = min(n, at+bits.TrailingZeros64(x)/8)
			}
		}
	}
	return n
}

// sortKey is eight bytes of r's name from skip as one big-endian word, a name
// that ends within them padded with zeros, so keys order as the names' bytes
// do up to a tie. text holds textSlack bytes past every name.
func sortKey(text []byte, r lentName, skip int) uint64 {
	left := int(r.size) - skip
	if left <= 0 {
		return 0
	}
	w := bits.ReverseBytes64(binary.LittleEndian.Uint64(text[int(r.off)+skip:]))
	if left < 8 {
		w &^= 1<<(64-8*left) - 1
	}
	return w
}

// sortPairRuns orders each run of sortRun pairs by key.
func sortPairRuns(pairs []sortPair) {
	for lo := 0; lo < len(pairs); lo += sortRun {
		run := pairs[lo:min(lo+sortRun, len(pairs))]
		for i := 1; i < len(run); i++ {
			p := run[i]
			j := i
			for j > 0 && run[j-1].key > p.key {
				run[j] = run[j-1]
				j--
			}
			run[j] = p
		}
	}
}

// mergePairRuns merges from's runs of w pairs two by two into to. Two already
// in order are copied, so a listing that comes sorted costs no merge.
func mergePairRuns(to, from []sortPair, w int) {
	for lo := 0; lo < len(from); lo += 2 * w {
		mid, hi := min(lo+w, len(from)), min(lo+2*w, len(from))
		switch {
		case mid == hi || from[mid-1].key <= from[mid].key:
			copy(to[lo:hi], from[lo:hi])
		case hi-mid == w:
			mergeEven(to[lo:hi], from[lo:mid], from[mid:hi])
		default:
			mergeOdd(to[lo:hi], from[lo:mid], from[mid:hi])
		}
	}
}

// mergeEven merges two runs of one length from both ends at once, half of to
// from each, so neither end can run past a run. Which pair is taken is worked
// out, not branched on: it is a coin's toss, which no processor foresees.
func mergeEven(to, l, r []sortPair) {
	w := len(l)
	r, to = r[:w], to[:2*w]
	low, high := 0, w-1 // the next of r from the front and from the back
	for k := range w {
		x, y := l[k-low], r[low]
		right := 0
		if y.key < x.key {
			right = 1
		}
		if right != 0 {
			x = y
		}
		to[k] = x
		low += right

		x, y = l[2*(w-1)-k-high], r[high]
		left := 0
		if y.key < x.key {
			left = 1
		}
		if left == 0 {
			x = y
		}
		to[2*w-1-k] = x
		high -= 1 - left
	}
}

// mergeOdd merges l and a shorter r.
func mergeOdd(to, l, r []sortPair) {
	i, j := 0, 0
	for i < len(l) && j < len(r) {
		if l[i].key <= r[j].key {
			to[i+j] = l[i]
			i++
		} else {
			to[i+j] = r[j]
			j++
		}
	}
	copy(to[i+copy(to[i+j:], l[i:])+j:], r[j:])
}
