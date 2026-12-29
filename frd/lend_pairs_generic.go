//go:build !(amd64 || arm64) || purego

package frd

// mergeRound and mergeFour are the merges written in Go, with no assembly here.
func mergeRound(to, l, r *sortPair, ln, rn, w int) (low, high int) {
	return mergeRoundGeneric(to, l, r, ln, rn, w)
}

func mergeFour(to, from *sortPair, w int) { mergeFourGeneric(to, from, w) }
