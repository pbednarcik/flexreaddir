//go:build frdscribble

package frd

// scribble writes over all a Lister lent, as its next listing may, so that a
// name kept past its time shows in every test that reads it.
func scribble(l *Lister) {
	for _, b := range [][]byte{l.buf[:cap(l.buf)], l.lent.text[:cap(l.lent.text)]} {
		for i := range b {
			b[i] = 0xff
		}
	}
	recs := l.lent.recs[:cap(l.lent.recs)]
	for i := range recs {
		recs[i] = lentName{off: 1 << 31, size: 1<<16 - 1, kind: dtWhiteout}
	}
}
