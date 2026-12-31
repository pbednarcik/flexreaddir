//go:build frdscribble && (darwin || linux || windows)

package frd

import "unsafe"

// scribble writes over all a Lister lent, as its next listing may, so that a
// name kept past its time shows in every test that reads it. It returns name,
// which may be one l lent, as it was, held where Lend copies it to.
func scribble(l *Lister, name string) string {
	dir := append(l.lent.dir[:0], name...)
	l.lent.dir = dir
	for _, b := range [][]byte{l.buf[:cap(l.buf)], l.lent.text[:cap(l.lent.text)]} {
		for i := range b {
			b[i] = 0xff
		}
	}
	recs := l.lent.recs[:cap(l.lent.recs)]
	for i := range recs {
		recs[i] = lentName{off: 1 << 31, size: 1<<16 - 1, kind: dtWhiteout}
	}
	return unsafe.String(unsafe.SliceData(dir), len(dir))
}
