//go:build darwin || linux

package frd

import "slices"

// grow makes s.text twice as long as buf, with what buf holds, and room for
// all the records of least bytes that fit it, so that the next listing, which
// reads as much at once, finds it.
func (s *lent) grow(buf []byte, least int) error {
	b, err := grown(buf, s.used)
	if err != nil {
		return err
	}
	s.text = b
	s.recs = slices.Grow(s.recs, len(b)/least-len(s.recs))
	return nil
}
