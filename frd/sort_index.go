package frd

// indexMax is the longest listing indexSort takes: its two index arrays are
// on the stack, and every index, and the mark ^uint16(0), fits a uint16.
const indexMax = 1024

const _ uint16 = indexMax // fails to build once indexMax outgrows a uint16

// indexBlock is the number of indices sorted by insertion before the first
// merge.
const indexBlock = 16

// lessName reports whether a sorts before b in CompareName's order. The first
// eight bytes of each name, read big-endian into one word, order exactly as
// the bytes do, so most pairs are decided without a call to compare strings.
func lessName(a, b string) bool {
	if len(a) >= 8 && len(b) >= 8 {
		if x, y := headWord(a), headWord(b); x != y {
			return x < y
		}
		return a[8:] < b[8:]
	}
	return a < b
}

// headWord is the first eight bytes of s as a big-endian word; len(s) >= 8.
func headWord(s string) uint64 {
	_ = s[7]
	return uint64(s[0])<<56 | uint64(s[1])<<48 | uint64(s[2])<<40 | uint64(s[3])<<32 |
		uint64(s[4])<<24 | uint64(s[5])<<16 | uint64(s[6])<<8 | uint64(s[7])
}

// indexSort sorts s by Name in CompareName's order, stable, in place and
// without allocating; len(s) must not exceed indexMax. It merge-sorts the
// entries' indices and then moves the entries into place in one final pass,
// so it pays on a listing in hash order, where a sort that moves entries moves
// them many times.
func indexSort(s []Entry) {
	n := len(s)
	var a, b [indexMax]uint16
	src, dst := a[:n], b[:n]
	for i := range src {
		src[i] = uint16(i)
	}
	for lo := 0; lo < n; lo += indexBlock {
		block := src[lo:min(lo+indexBlock, n)]
		for i := 1; i < len(block); i++ {
			x := block[i]
			j := i
			for j > 0 && lessName(s[x].Name, s[block[j-1]].Name) {
				block[j] = block[j-1]
				j--
			}
			block[j] = x
		}
	}
	for width := indexBlock; width < n; width *= 2 {
		for lo := 0; lo < n; lo += 2 * width {
			mid, hi := min(lo+width, n), min(lo+2*width, n)
			if mid == hi || !lessName(s[src[mid]].Name, s[src[mid-1]].Name) {
				copy(dst[lo:hi], src[lo:hi])
				continue
			}
			i, j, k := lo, mid, lo
			for i < mid && j < hi {
				if lessName(s[src[j]].Name, s[src[i]].Name) {
					dst[k] = src[j]
					j++
				} else {
					dst[k] = src[i]
					i++
				}
				k++
			}
			k += copy(dst[k:], src[i:mid])
			copy(dst[k:], src[j:hi])
		}
		src, dst = dst, src
	}
	// src[i] is the index of the entry that belongs at i. Each cycle of that
	// permutation is walked with its first entry held aside, and a slot is
	// marked once its entry is in place.
	const placed = ^uint16(0)
	for i := range n {
		if src[i] == placed || int(src[i]) == i {
			continue
		}
		first := s[i]
		j := i
		for {
			k := int(src[j])
			src[j] = placed
			if k == i {
				s[j] = first
				break
			}
			s[j] = s[k]
			j = k
		}
	}
}
