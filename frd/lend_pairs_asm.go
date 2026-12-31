//go:build (amd64 || arm64) && !purego

package frd

// mergeRound is mergeRoundGeneric in assembly.
//
//go:noescape
func mergeRound(to, l, r *sortPair, ln, rn, w int) (low, high int)

// mergeFour is mergeFourGeneric in assembly, both merges in one loop: neither
// waits for the other, and a processor works on both at once.
//
//go:noescape
func mergeFour(to, from *sortPair, w int)
