package frd

import (
	"encoding/binary"
	"io/fs"
	"math/bits"
	"syscall"
	"unsafe"
)

// Lend lists the directory open at fd as [Lister.AppendHandle] does, and
// lends the result instead of making an Entry for each name: a [Listing] is
// small records over memory of the Lister's. On macOS and Linux that is what
// the system wrote, with no name copied out of it, except for a macOS directory
// whose records, listed with their stamps, outgrow the Lister's buffer. Lend
// allocates nothing where the memory the Lister keeps is large enough.
//
// The Listing, every name taken from it and every Entry its Stat returns are
// valid until the next call on the Lister, whether Lend, AppendDir or
// AppendHandle and whether it fails or not. That call writes over them: a name
// kept past it holds other bytes, and the old Listing answers wrongly or
// panics. A name kept longer is copied with [strings.Clone] before.
//
// The handle's position, [Lister.Rewind] and [Lister.Names] act as in
// AppendHandle, and so does name, of which the Lister keeps a copy, so it may
// be one it lent. Errors come with the entries read before them. A directory
// whose names and stamps take more than 1 GiB of the Lister's memory is refused
// with syscall.EOVERFLOW. On platforms other than macOS, Linux and Windows Lend
// returns an *os.PathError wrapping [errors.ErrUnsupported].
//
// What differs is a file's stamps, its size, times and id, which
// [Listing.Stat] answers one entry at a time. On macOS and Windows they come
// with the directory's records, so a caller who wants names alone sets Names
// here too. On Linux Lend reads none, and Stat asks the kernel: what
// AppendHandle meets as it stats each file, a removed one or a directory that
// may be read but not searched, Lend does not see and Stat does.
//
// So on Linux the handle is in use until the last Stat, elsewhere until Lend
// returns. One taken from [os.File.Fd] needs that File kept reachable until
// then, by [runtime.KeepAlive] after the last Stat: its finalizer closes the
// descriptor, and Stat would answer from whatever directory is given the
// number next.
//
// The Lister keeps the memory a large directory took until the smaller ones
// listed since have together read twice as much, so a walk that meets large
// and small ones in turn does not make it again for each.
func (l *Lister) Lend(fd uintptr, name string) (Listing, error) {
	return l.lend(fd, name)
}

// A Listing is a directory's entries as [Lister.Lend] lends them, by index
// from 0 to Len()-1, in the order the system gave them until SortByName. It
// and all it answers are valid until the next call on its Lister, and as the
// Lister it is for one goroutine at a time, Stat and SortByName included. Len,
// Name, Type and Flags alone only read it: several goroutines may call them at
// once, also while one goroutine calls Stat, and while none calls anything else
// on the Listing or its Lister. A copy of a Listing is the same Listing. The
// zero Listing is empty.
type Listing struct {
	s    *lent
	text []byte
	recs []lentName
}

// Len is the number of entries; "." and ".." are not among them.
func (ls Listing) Len() int { return len(ls.recs) }

// Name is entry i's name within its directory, lent: it is valid until the
// next call on the Lister, which may change its bytes, so it is no map key and
// no field of what outlives that call. Keep a [strings.Clone] of it, never the
// string itself.
func (ls Listing) Name(i int) string { return ls.recs[i].in(ls.text) }

// Type is entry i's type, as [Entry].Type holds it.
func (ls Listing) Type(i int) fs.FileMode { return kindModes[ls.recs[i].kind&15] }

// Flags is what Lend saw of entry i's name as it read it, whatever its Type and
// under [Lister.Names] too.
func (ls Listing) Flags(i int) NameFlags { return ls.recs[i].flags }

// Stat returns entry i as AppendHandle would have listed it, its Name lent.
// For anything but a regular file, and under [Lister.Names], that is its name
// and type alone, and costs no system call.
//
// A regular file's stamps came with the directory's own records on macOS and
// Windows, so there Stat reads them from memory and never fails. On Linux it
// is one statx of the name in the directory, so a caller asks only for the
// files it wants, and the handle given to Lend must still be open: one from
// [os.File.Fd] with its File kept reachable past the last Stat, by
// [runtime.KeepAlive]. A file that is gone by then is an error matching
// [fs.ErrNotExist], where AppendHandle leaves it out; one replaced by
// something else is returned with its new Type. An error is an *os.PathError
// as AppendHandle's.
//
// Two goroutines must not call Stat on one Lister's Listing at once: on Linux
// the kernel answers into memory of the Lister's, and one file would be given
// the other's stamps.
func (ls Listing) Stat(i int) (Entry, error) {
	r := ls.recs[i]
	e := Entry{Name: r.in(ls.text), Type: kindModes[r.kind&15]}
	if r.kind != dtRegular || ls.s.names {
		return e, nil
	}
	err := ls.s.stat(ls.text, r, &e)
	return e, err
}

// SortByName sorts the Listing in place by name, byte by byte, the order
// [SortByName] gives, equal names as they came. It allocates nothing once the
// Lister has sorted a listing as long. An index taken before names another
// entry after, in every copy of the Listing.
func (ls Listing) SortByName() {
	if len(ls.recs) > 1 {
		ls.s.sort(ls.text, ls.recs)
	}
}

// NameFlags is what is known of a name without reading it again. Test for one
// flag with &: a later version may set others beside it.
type NameFlags uint8

const (
	// NameNonASCII says the name holds a byte over 0x7F.
	NameNonASCII NameFlags = 1 << iota
	// NameDot says the name begins with a dot.
	NameDot
)

// lentName is one entry: where its name lies in the listing's text, its type
// as a kind, and its flags.
type lentName struct {
	off   uint32
	size  uint16
	kind  uint8
	flags NameFlags
}

// in is the name in text, checked, so that a record read after its time gives
// a wrong name or a panic and never memory that is not text's.
func (r lentName) in(text []byte) string {
	_ = text[:int(r.off)+int(r.size)]
	return unsafe.String((*byte)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(text)), r.off)), int(r.size))
}

// A kind is a DT_* type, so that a dirent's needs no translation; the two
// Windows types with no DT_* take values no system uses.
const (
	kindDirIrregular = 3 // a directory under a reparse tag of no known type
	kindDirSocket    = 5
)

// kindModes is each kind's type bits, as direntryMode and attrMode give them.
var kindModes = [16]fs.FileMode{
	dtFifo:           fs.ModeNamedPipe,
	dtChar:           fs.ModeDevice | fs.ModeCharDevice,
	kindDirIrregular: fs.ModeDir | fs.ModeIrregular,
	dtDir:            fs.ModeDir,
	kindDirSocket:    fs.ModeDir | fs.ModeSocket,
	dtBlock:          fs.ModeDevice,
	dtRegular:        0,
	dtLink:           fs.ModeSymlink,
	dtSocket:         fs.ModeSocket,
	dtWhiteout:       fs.ModeIrregular,
}

// kindOf is the kind whose mode is m.
func kindOf(m fs.FileMode) uint8 {
	switch m {
	case 0:
		return dtRegular
	case fs.ModeDir:
		return dtDir
	case fs.ModeSymlink:
		return dtLink
	case fs.ModeNamedPipe:
		return dtFifo
	case fs.ModeSocket:
		return dtSocket
	case fs.ModeDevice | fs.ModeCharDevice:
		return dtChar
	case fs.ModeDevice:
		return dtBlock
	case fs.ModeDir | fs.ModeIrregular:
		return kindDirIrregular
	case fs.ModeDir | fs.ModeSocket:
		return kindDirSocket
	}
	return dtWhiteout
}

const (
	textSlack = 8       // bytes past the last name in a text, so a word read at any name lies in it
	textRoom  = 4096    // the least a buffer offers the kernel, more than any record takes
	textMax   = 1 << 30 // the most a text grows to, well within lentName.off
	textKept  = 64 << 10
	recsKept  = textKept / 8
	pairsKept = 2 * 1024
)

// lent is what a Lister keeps of the listing it lends.
type lent struct {
	text  []byte     // the bytes the names lie in, once they outgrow the Lister's buffer; on Windows always
	recs  []lentName // the entries
	pairs []sortPair // what a sort works in
	used  int        // the bytes of text the last listing filled
	idle  int        // the bytes read since the last listing that needed what is kept

	handle
	dir   []byte // the directory's name, a copy
	names bool
}

// begin readies s for a listing of dir. Past what is always kept it lets go of
// all it holds once the listings that needed less than a quarter of it have
// read twice as many bytes, for a buffer grown by doubling makes twice its
// size, and the memory made again is never more than what was listed; each
// counts as the least it offered the kernel. Text, records and pairs are each
// weighed only where they are past what is kept: a Lister may never sort, or
// list many names within its own buffer. Records take a third of the text at
// most, except where a text is packed and may hold a short name alone, and a
// sort takes two pairs a name.
func (s *lent) begin(fd uintptr, dir string, namesOnly bool) {
	text, recs, pairs := cap(s.text) > textKept, cap(s.recs) > recsKept, cap(s.pairs) > pairsKept
	if text || recs || pairs {
		names := len(s.recs)
		if (!text || s.used < cap(s.text)/4) && (!recs || names < cap(s.recs)/4) && (!pairs || names < cap(s.pairs)/8) {
			s.idle += max(s.used, textRoom)
		} else {
			s.idle = 0
		}
		if s.idle/2 >= max(cap(s.text), cap(s.recs)*int(unsafe.Sizeof(lentName{})), cap(s.pairs)*int(unsafe.Sizeof(sortPair{}))) {
			s.text, s.recs, s.pairs, s.idle = nil, nil, nil, 0
		}
	}
	s.recs, s.used = s.recs[:0], 0
	s.fd, s.dir, s.names = fd, append(s.dir[:0], dir...), namesOnly
}

// grown is a buffer twice as long as buf that begins with its first n bytes.
func grown(buf []byte, n int) ([]byte, error) {
	if len(buf) > textMax/2 {
		return nil, syscall.EOVERFLOW
	}
	b := make([]byte, 2*len(buf))
	copy(b, buf[:n])
	return b, nil
}

const (
	ones  = 0x0101010101010101
	highs = 0x8080808080808080
)

// flagged is the flags of a name that begins with first's low byte and whose
// bytes gather in high.
func flagged(first, high uint64) NameFlags {
	var f NameFlags
	if high&highs != 0 {
		f = NameNonASCII
	}
	if first&0xff == '.' {
		f |= NameDot
	}
	return f
}

// spanName reads the name that begins at buf[at:] a word at a time: its
// length to its NUL, area or more where the area bytes there hold none, and
// its flags. dots is whether it is "." or "..". buf holds textSlack bytes past
// the area.
func spanName(buf []byte, at, area int) (size int, flags NameFlags, dots bool) {
	var first, high uint64
	for k := 0; k < area; k += 8 {
		w := binary.LittleEndian.Uint64(buf[at+k:])
		z := (w - ones) &^ w & highs
		if z != 0 {
			size = k + bits.TrailingZeros64(z)>>3
			w &= z&-z - 1 // up to the NUL's own high bit, which it has not
		}
		if k == 0 {
			first = w
		}
		high |= w
		if z != 0 {
			return size, flagged(first, high), first == '.' || first == '.'|'.'<<8
		}
	}
	return area, 0, false
}

// flagsOf is the flags of a whole name.
func flagsOf(name []byte) NameFlags {
	var high uint64
	rest := name
	for ; len(rest) >= 8; rest = rest[8:] {
		high |= binary.LittleEndian.Uint64(rest)
	}
	for _, c := range rest {
		high |= uint64(c)
	}
	return flagged(uint64(name[0]), high)
}

// settle asks stat for the type of each entry from the from-th on whose
// record gave none, by its name where it lies, NUL after it. An entry stat
// does not find is dropped; at an error the listing ends before the entry it
// met.
func (s *lent) settle(from int, text []byte, stat func(name []byte, e *Entry) (bool, error)) error {
	kept := s.recs[:from]
	for _, r := range s.recs[from:] {
		if r.kind == dtUnknown {
			var e Entry
			found, err := stat(text[r.off:][:r.size], &e)
			if err != nil {
				s.recs = kept
				return err
			}
			if !found {
				continue
			}
			r.kind = kindOf(e.Type)
		}
		kept = append(kept, r)
	}
	s.recs = kept
	return nil
}

// stampBytes is what a text holds before a regular file's name where the
// directory's records carry its stamps.
const stampBytes = 4 * 8

// putStamp writes a regular file's stamps to b.
func putStamp(b []byte, size, modTime, chgTime int64, fileID uint64) {
	ne := binary.NativeEndian
	b = b[:stampBytes]
	ne.PutUint64(b, uint64(size))
	ne.PutUint64(b[8:], uint64(modTime))
	ne.PutUint64(b[16:], uint64(chgTime))
	ne.PutUint64(b[24:], fileID)
}

// readStamp fills e with the stamps that lie before the name of r in text.
func readStamp(text []byte, r lentName, e *Entry) {
	ne := binary.NativeEndian
	b := text[int(r.off)-stampBytes:][:stampBytes]
	e.Size = int64(ne.Uint64(b))
	e.ModTimeNanos = int64(ne.Uint64(b[8:]))
	e.ChangeTimeNanos = int64(ne.Uint64(b[16:]))
	e.FileID = ne.Uint64(b[24:])
}
