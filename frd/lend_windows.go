package frd

import (
	"encoding/binary"
	"syscall"
)

// read lists the directory through l's buffer, call by call, onto the end of one
// block of decoded names and stamps, which it returns with textSlack bytes
// past them: the text of s's entries.
func (s *lent) read(l *Lister) ([]byte, error) {
	buf := l.buffer()
	s.attrs = l.Attributes
	if s.text == nil {
		s.text = make([]byte, 0, textRoom)
	}
	text := s.text[:0]
	err := eachBuffer(s.fd, buf, s.names, l.Rewind, func(l layout) (err error) {
		if len(text) > textMax {
			return syscall.EOVERFLOW
		}
		text, err = s.addFullInfos(text, buf, l, s.names, s.attrs)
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

// attrBytes is what a text holds before an entry's name, and before the stamps
// there, where its attributes are kept.
const attrBytes = 40

// Attributes is what the directory's record said of entry i, whatever its Type:
// its attributes, times and size as os.Lstat has them, and the tag of a reparse
// point, a link or a cloud file for one, 0 for any other entry. ok is false where
// [Lister.Attributes] was not set for the listing. It costs no system call, and
// the answer is the caller's to keep. The record is the file system's note in the
// directory: NTFS brings the size and times there up to date late for a file
// written by another of its names or still open for writing.
func (ls Listing) Attributes(i int) (data syscall.Win32FileAttributeData, tag uint32, ok bool) {
	if ls.s == nil || !ls.s.attrs {
		return data, 0, false
	}
	r := ls.recs[i]
	at := int(r.off) - attrBytes
	if r.kind == dtRegular && !ls.s.names {
		at -= stampBytes
	}
	b := ls.text[at:][:attrBytes]
	le := binary.LittleEndian
	time := func(at int) syscall.Filetime {
		return syscall.Filetime{LowDateTime: le.Uint32(b[at:]), HighDateTime: le.Uint32(b[at+4:])}
	}
	return syscall.Win32FileAttributeData{
		FileAttributes: le.Uint32(b[32:]),
		CreationTime:   time(0),
		LastAccessTime: time(8),
		LastWriteTime:  time(16),
		FileSizeHigh:   le.Uint32(b[28:]),
		FileSizeLow:    le.Uint32(b[24:]),
	}, le.Uint32(b[36:]), true
}

// handle is the directory a lent listing is of, and whether the text holds each
// entry's attributes.
type handle struct {
	fd    uintptr
	attrs bool
}
