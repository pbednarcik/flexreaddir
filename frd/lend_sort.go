package frd

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// sortRun is the longest listing, and the longest group of names tied in their
// keys, an insertion sorts: so few names' keys would cost two readings of each
// name before the first compare.
const sortRun = 12

// sort orders recs by the bytes of their names in text, equal names as they
// came: what comes nearly in order by moving the few that are late, all else by
// key, so that a compare reads two words and no name.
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
	late, few := s.setLate(text, recs)
	if few {
		if len(late) > 0 {
			placeLate(text, recs, late, s.pairs[len(late):2*len(late)])
		}
		return
	}
	pairs, spare := s.room(n)
	for i, r := range recs {
		pairs[i].rec = r
	}
	sortPairs(text, pairs, spare, 0)
	for i := range recs {
		recs[i] = pairs[i].rec
	}
}

// room is n pairs and as many to spare, of what s keeps.
func (s *lent) room(n int) (pairs, spare []sortPair) {
	if cap(s.pairs) < 2*n {
		s.pairs = make([]sortPair, max(2*n, min(2*cap(s.pairs), pairsKept)))
	}
	return s.pairs[:n], s.pairs[n : 2*n]
}

// lateShare is how many entries there are for each that may be late in a listing
// nearly in order, and fallShare how many for each that may come before the one
// just ahead of it, past the first two: in a hash order every other one does,
// which shows itself within a few names.
const (
	lateShare = 8
	fallShare = 32
)

// setLate copies to s.pairs the entries that are late, each before one that came
// ahead of it, and where it lies as its key; the others are in order. NTFS lists
// most directories with none, and one compare a name shows it, where the keys
// take two readings of each. It lists others with a few, for in its order an
// underscore is behind the letters, and names that share a start with one come
// late together. few is whether they are few; recs are left as they came.
func (s *lent) setLate(text []byte, recs []lentName) (late []sortPair, few bool) {
	last, falls := recs[0].in(text), 0
	for i, r := range recs[1:] {
		name := r.in(text)
		if name >= last {
			last = name
			continue
		}
		if name < recs[i].in(text) {
			falls++
		}
		if len(late) == len(recs)/lateShare || falls > 2+i/fallShare {
			return nil, false
		}
		if late == nil {
			late, _ = s.room(len(recs))
			late = late[:0]
		}
		late = append(late, sortPair{key: uint64(i + 1), rec: r})
	}
	return late, true
}

// placeLate sorts recs, all in order but late, with spare, as long as late: it
// closes the gaps late leaves, sorts late, and puts it in from the last on. An
// equal name that is not late came first, for what came after a late one is
// greater.
func placeLate(text []byte, recs []lentName, late, spare []sortPair) {
	at := int(late[0].key)
	for i, p := range late {
		end := len(recs)
		if i+1 < len(late) {
			end = int(late[i+1].key)
		}
		at += copy(recs[at:], recs[int(p.key)+1:end])
	}
	if len(late) > 1 {
		sortPairs(text, late, spare, 0)
	}
	for i := len(late) - 1; i >= 0; i-- {
		name := late[i].rec.in(text)
		lo, hi := 0, at
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if recs[mid].in(text) <= name {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		copy(recs[lo+i+1:], recs[lo:at])
		recs[lo+i] = late[i].rec
		at = lo
	}
}

// sortPairs orders pairs by their names, all alike in their first skip bytes,
// with spare for its passes: by the eight bytes past what they all share, then
// each group those left tied by what follows them.
func sortPairs(text []byte, pairs, spare []sortPair, skip int) {
	skip = sharedStart(text, pairs, skip)
	first, differ := sortKey(text, pairs[0].rec, skip), uint64(0)
	for i := range pairs {
		key := sortKey(text, pairs[i].rec, skip)
		pairs[i].key = key
		differ |= key ^ first
	}
	if !inOrder(pairs) {
		sortKeys(pairs, spare[:len(pairs)], differ)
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

// inOrder reports whether pairs are in order of their keys, as NTFS lists, or
// are now, having come in strictly falling order, as tmpfs lists. A hash order
// shows itself within a few pairs.
func inOrder(pairs []sortPair) bool {
	n := len(pairs)
	i := 1
	if pairs[0].key <= pairs[1].key {
		for i < n && pairs[i-1].key <= pairs[i].key {
			i++
		}
		return i == n
	}
	for i < n && pairs[i-1].key > pairs[i].key {
		i++
	}
	if i == n {
		slices.Reverse(pairs)
	}
	return i == n
}

// sortTied orders pairs whose names are alike in skip bytes and in their keys,
// the eight after those. A name that ends within its key is the start of every
// longer one, and differs from another that does only in the zeros a key is
// padded with: those come first, the shorter before. A short group goes by one
// more key a name, and by the names themselves where that ties too.
func sortTied(text []byte, pairs, spare []sortPair, skip int) {
	skip += 8
	if len(pairs) <= sortRun {
		for i, p := range pairs {
			p.key = sortKey(text, p.rec, skip)
			j := i
			for j > 0 && (pairs[j-1].key > p.key || pairs[j-1].key == p.key && pairs[j-1].rec.in(text) > p.rec.in(text)) {
				pairs[j] = pairs[j-1]
				j--
			}
			pairs[j] = p
		}
		return
	}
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
