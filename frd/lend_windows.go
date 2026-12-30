package frd

import "syscall"

// read lists the directory through buf, call by call, onto the end of one
// block of decoded names and stamps, which it returns with textSlack bytes
// past them: the text of s's entries.
func (s *lent) read(buf []byte, rewind, _ bool) ([]byte, error) {
	if s.text == nil {
		s.text = make([]byte, 0, textRoom)
	}
	text := s.text[:0]
	err := eachBuffer(s.fd, buf, s.names, rewind, func(l layout) (err error) {
		if len(text) > textMax {
			return syscall.EOVERFLOW
		}
		text, err = s.addFullInfos(text, buf, l, s.names)
		return err
	})
	s.used = len(text)
	text = append(text, make([]byte, textSlack)...)
	s.text = text
	return text, err
}

// stat fills e, the regular file of r, with what its record held.
func (*lent) stat(text []byte, r lentName, e *Entry) error {
	readStamp(text, r, e)
	return nil
}

// handle is the directory a lent listing is of.
type handle struct{ fd uintptr }
