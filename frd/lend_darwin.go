package frd

import (
	"errors"
	"slices"
	"syscall"
)

// direntryLeast is the least a getdirentries64 record takes, padded to four.
const direntryLeast = (direntryHeader + 2 + 3) &^ 3

// read reads the directory to its end and returns the text of s's entries: l's buffer
// where its records fit it, else one that holds more. The names alone lie in it
// as the kernel wrote them.
func (s *lent) read(l *Lister) ([]byte, error) {
	buf := l.buffer()
	if err := toStart(int(s.fd), l.Rewind); err != nil {
		return buf, err
	}
	if !s.names {
		return s.readRecords(buf)
	}
	if s.text != nil {
		buf = s.text
	}
	for {
		if len(buf)-textSlack-s.used < textRoom {
			if err := s.grow(buf, direntryLeast); err != nil {
				return buf, err
			}
			buf = s.text
		}
		if done, err := s.moreNames(buf); done || err != nil {
			return buf, err
		}
	}
}

// readRecords is read with stamps. A record is several times what is kept of
// it, so where they outgrow buf each bufferful is packed into s.text and buf
// filled again.
func (s *lent) readRecords(buf []byte) ([]byte, error) {
	packed, end := 0, 0 // the entries that lie in s.text, and the bytes of it they fill
	for {
		done, err := s.moreRecords(buf)
		full := len(buf)-textSlack-s.used < largestRecord
		if done || err != nil {
			if packed == 0 {
				return buf, err
			}
			full = true
		}
		if full {
			var perr error
			if end, perr = s.pack(buf, packed, end); perr != nil {
				s.recs = s.recs[:packed]
				return s.text, perr
			}
			packed, s.used = len(s.recs), 0
		}
		if done || err != nil {
			s.used = end
			return s.text, err
		}
	}
}

// pack moves the names of s.recs[from:], and the stamps before a file's, out of
// buf to s.text[at:], and returns where they end.
func (s *lent) pack(buf []byte, from, at int) (int, error) {
	need := at + textSlack
	for _, r := range s.recs[from:] {
		need += r.held()
	}
	if need > len(s.text) {
		size := max(len(s.text), textKept)
		for size < need {
			size *= 2
		}
		if size > textMax {
			return at, syscall.EOVERFLOW
		}
		text := make([]byte, size)
		copy(text, s.text[:at])
		s.text = text
	}
	for i := range s.recs[from:] {
		r := &s.recs[from+i]
		n, end := r.held(), int(r.off)+int(r.size)
		copy(s.text[at:at+n], buf[end-n:end])
		at += n
		r.off = uint32(at - int(r.size))
	}
	return at, nil
}

// held is the bytes kept of r where stamps are listed.
func (r lentName) held() int {
	if r.kind == dtRegular {
		return stampBytes + int(r.size)
	}
	return int(r.size)
}

// moreRecords adds the entries of one getattrlistbulk call past what buf
// holds, and reports whether the directory is at its end, as readBulk finds
// it.
func (s *lent) moreRecords(buf []byte) (done bool, err error) {
	fd := int(s.fd)
	room := buf[:len(buf)-textSlack]
	n, err := getattrlistbulk(fd, &requested, room[s.used:])
	if errors.Is(err, syscall.EINTR) {
		return false, nil
	}
	if err != nil || n == 0 {
		return true, err
	}
	s.recs = slices.Grow(s.recs, max(0, min(n, (len(room)-s.used)/recordHeader)))
	var apfs bool
	end, err := s.addRecords(room, s.used, n, func(fsid uint64) bool {
		v, ok := volumeFor(fd, fsid)
		apfs = v.apfs
		return ok && persists(v.caps)
	})
	s.used = (end + 7) &^ 7
	return apfs && len(room)-end >= largestRecord, err
}

// moreNames is moreRecords by one getdirentries64 call, as readNames makes it.
func (s *lent) moreNames(buf []byte) (done bool, err error) {
	fd := int(s.fd)
	room := buf[s.used : len(buf)-textSlack]
	clear(room[len(room)-4:]) // a kernel that writes no flag word leaves no end claimed
	var pos int64
	n, err := getdirentries64(fd, room, &pos)
	if errors.Is(err, syscall.EINTR) {
		return false, nil
	}
	if err != nil {
		return true, namesError(fd, err)
	}
	if n == 0 {
		return true, nil
	}
	s.recs = slices.Grow(s.recs, n/direntryLeast)
	from := len(s.recs)
	unknown, err := s.addDirentries(buf, s.used, s.used+n)
	if unknown {
		serr := s.settle(from, buf, func(name []byte, e *Entry) (bool, error) { return typeAt(fd, name, e) })
		if serr != nil {
			err = serr
		}
	}
	s.used += n
	return endOfDirectory(room, n), err
}

// stat fills e, the regular file of r, with what its record held.
func (*lent) stat(text []byte, r lentName, e *Entry) error {
	readStamp(text, r, e)
	return nil
}

// handle is the directory a lent listing is of.
type handle struct{ fd uintptr }
