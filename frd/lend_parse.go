package frd

import (
	"encoding/binary"
	"math/bits"
	"os"
)

// nameMax is the longest name a lentName holds, many times any system's.
const nameMax = 1<<16 - 1

// addDirents adds an entry for each linux_dirent64 record in buf[at:end], as
// parseDirents does, its name left where it lies. unknown is whether a
// record's type is one only a stat resolves, which settle then asks for. buf
// holds textSlack bytes past end.
func (s *lent) addDirents(buf []byte, at, end int) (unknown bool, err error) {
	le, ne := binary.LittleEndian, binary.NativeEndian
	recs := s.recs
	for at < end {
		rec := buf[at : end+textSlack]
		if len(rec) < direntHeader+textSlack {
			err = ErrMalformed
			break
		}
		length := int(ne.Uint16(rec[16:]))
		if length <= direntHeader || length > len(rec)-textSlack {
			err = ErrMalformed
			break
		}
		// The name's end, by the first word with a zero byte, and its flags.
		first := le.Uint64(rec[direntHeader:])
		w, k := first, direntHeader
		var high uint64
		z := (w - ones) &^ w & highs
		for z == 0 {
			high |= w
			if k += 8; k >= length {
				break
			}
			w = le.Uint64(rec[k:])
			z = (w - ones) &^ w & highs
		}
		size := k + bits.TrailingZeros64(z)>>3 - direntHeader
		if size == 0 || size >= length-direntHeader {
			err = ErrMalformed
			break
		}
		w &= z&-z - 1 // the name's own bytes
		if k == direntHeader {
			first = w
		}
		if first != '.' && first != '.'|'.'<<8 {
			kind := knownKind(rec[direntHeader-1])
			unknown = unknown || kind == dtUnknown
			recs = append(recs, lentName{off: uint32(at + direntHeader), size: uint16(size), kind: kind, flags: flagged(first, high|w)})
		}
		at += length
	}
	s.recs = recs
	return unknown, err
}

// knownKind is dtype where direntMode knows it, and dtUnknown elsewhere.
func knownKind(dtype byte) uint8 {
	const known = 1<<dtFifo | 1<<dtChar | 1<<dtDir | 1<<dtBlock | 1<<dtRegular | 1<<dtLink | 1<<dtSocket
	if dtype < 16 && known>>dtype&1 != 0 {
		return dtype
	}
	return dtUnknown
}

// addDirentries is addDirents for the getdirentries64 records parseDirentries
// reads.
func (s *lent) addDirentries(buf []byte, at, end int) (unknown bool, err error) {
	le := binary.LittleEndian
	for at < end {
		if end-at < direntryHeader {
			return unknown, &os.PathError{Op: namesOp, Err: ErrMalformed}
		}
		length := int(le.Uint16(buf[at+16:]))
		if length <= direntryHeader || length > end-at {
			return unknown, &os.PathError{Op: namesOp, Err: ErrMalformed}
		}
		if le.Uint64(buf[at:]) != 0 { // else deleted: the kernel owes it no name
			name := at + direntryHeader
			size, flags, dots := spanName(buf, name, length-direntryHeader)
			if size == 0 || size >= length-direntryHeader || size != int(le.Uint16(buf[at+18:])) {
				return unknown, &os.PathError{Op: namesOp, Err: ErrMalformed}
			}
			if !dots {
				kind := buf[at+direntryHeader-1]
				if kind != dtWhiteout {
					kind = knownKind(kind)
				}
				unknown = unknown || kind == dtUnknown
				s.recs = append(s.recs, lentName{off: uint32(name), size: uint16(size), kind: kind, flags: flags})
			}
		}
		at += length
	}
	return unknown, nil
}

// addRecords adds an entry for each of the n getattrlistbulk records at
// buf[at:], as parseRecords does, and returns the offset in buf at which they
// ended. A regular file's stamps are written over its record's header, in the
// stampBytes before its name, which the header is never shorter than.
func (s *lent) addRecords(buf []byte, at, n int, persistent func(fsid uint64) bool) (int, error) {
	var fsid uint64
	asked, keep, long := false, false, false
	end, err := eachRecord(buf[at:], n, func(r record) {
		if !asked || r.mode.IsRegular() && r.fsid != fsid {
			fsid, asked, keep = r.fsid, true, persistent(r.fsid)
		}
		if len(r.name) > nameMax {
			long = true
		}
		if long {
			return
		}
		off := cap(buf) - cap(r.name) // a slice of buf, whose room ends where buf's does
		if r.mode.IsRegular() {
			if !keep {
				r.fileID = 0
			}
			putStamp(buf[off-stampBytes:off], r.size, r.modTime, r.chgTime, r.fileID)
		}
		s.recs = append(s.recs, lentName{off: uint32(off), size: uint16(len(r.name)), kind: kindOf(r.mode), flags: flagsOf(r.name)})
	})
	if long {
		err = ErrMalformed
	}
	return at + end, err
}

// appendAttributes appends to text, of the record of layout l that begins buf,
// the creation, access and write times, the size, the attributes and, of a
// reparse point, the tag, each as it lies there: attrBytes in all.
func appendAttributes(text, buf []byte, l layout) []byte {
	text = append(text, buf[8:32]...)
	text = append(text, buf[40:48]...)
	text = append(text, buf[56:60]...)
	if buf[57]&(attrReparsePoint>>8) == 0 {
		return append(text, 0, 0, 0, 0) // the extended attributes' size, in FILE_FULL_DIR_INFO
	}
	return append(text, buf[l.tag:l.tag+4]...)
}

// addFullInfos adds an entry for each record of layout l chained in buf, as
// parseFullInfo does, its name decoded onto the end of text, after its stamps
// for a regular file unless names is set, and its attributes before those where
// attrs is, and returns text extended.
func (s *lent) addFullInfos(text, buf []byte, l layout, names, attrs bool) ([]byte, error) {
	le := binary.LittleEndian
	for {
		if len(buf) < l.header {
			return text, ErrMalformed
		}
		next := int(le.Uint32(buf))
		nameLen := int(le.Uint32(buf[60:]))
		if nameLen < 2 || nameLen%2 != 0 || nameLen > len(buf)-l.header {
			return text, ErrMalformed
		}
		if u := buf[l.header : l.header+nameLen]; !dotOrDotDot(u) {
			kind := kindOf(attrMode(le.Uint32(buf[56:]), le.Uint32(buf[l.tag:])))
			if attrs {
				text = appendAttributes(text, buf, l)
			}
			if kind == dtRegular && !names {
				var e Entry
				fullInfoStamp(&e, buf, l)
				text = append(text, make([]byte, stampBytes)...)
				putStamp(text[len(text)-stampBytes:], e.Size, e.ModTimeNanos, e.ChangeTimeNanos, e.FileID)
			}
			at := len(text)
			var ok bool
			if text, ok = appendUTF16(text, u); !ok || len(text)-at > nameMax {
				return text[:at], ErrMalformed
			}
			name := text[at:]
			s.recs = append(s.recs, lentName{off: uint32(at), size: uint16(len(name)), kind: kind, flags: flagsOf(name)})
		}
		if next == 0 {
			return text, nil
		}
		if next < l.header+nameLen || next > len(buf) {
			return text, ErrMalformed
		}
		buf = buf[next:]
	}
}
