package frd

import (
	"errors"
	"slices"
	"syscall"
)

// direntryLeast is the least a getdirentries64 record takes, padded to four.
const direntryLeast = (direntryHeader + 2 + 3) &^ 3

// read reads the directory to its end into one buffer, buf until its records
// outgrow it, and returns that buffer, the text of s's entries.
func (s *lent) read(buf []byte, rewind bool) ([]byte, error) {
	if err := toStart(int(s.fd), rewind); err != nil {
		return buf, err
	}
	if s.text != nil {
		buf = s.text
	}
	least := recordHeader
	if s.names {
		least = direntryLeast
	}
	for {
		if len(buf)-textSlack-s.used < textRoom {
			if err := s.grow(buf, least); err != nil {
				return buf, err
			}
			buf = s.text
		}
		var done bool
		var err error
		if s.names {
			done, err = s.moreNames(buf)
		} else {
			done, err = s.moreRecords(buf)
		}
		if done || err != nil {
			return buf, err
		}
	}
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
