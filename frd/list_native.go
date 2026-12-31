//go:build darwin || linux || windows

package frd

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

const bufferBytes = 64 << 10

// A Lister lists directories into a buffer it owns, so a walker that keeps
// one per goroutine for a whole walk allocates that buffer once.
//
// The zero Lister is ready to use. A Lister must not be used by two
// goroutines at once, nor copied after its first use.
type Lister struct {
	// Names, when set, lists names and types only: every Entry carries Name
	// and Type, and Size, ModTimeNanos, ChangeTimeNanos and FileID are zero.
	// On macOS it lists by getdirentries64, which reads the directory's
	// records alone, so it costs the same whether or not the files' vnodes
	// are cached, and needs list permission only; an entry whose record
	// carries no type (never on APFS; /dev/fd for one) is stat'ed for it,
	// which needs search permission too. Set it before the first
	// call on a directory and keep it for that directory: the two macOS
	// calls keep the descriptor's position differently, so mixing them on
	// one descriptor repeats or skips entries.
	//
	// getdirentries64 is libSystem's private __getdirentries64, the call
	// readdir is built on, and it is linked by every macOS binary that
	// imports this package, whether or not Names is set; the App Store
	// rejects a submitted binary that imports it. A command-line tool or a
	// server is not affected.
	Names bool

	// Rewind, when set, lists every directory from its first entry rather
	// than from the handle's position, so a handle listed before lists again
	// in full. On Windows the first call asks the restart form of its class,
	// with no extra call; on Linux and macOS the descriptor is first moved to its
	// start with lseek. Two listings of one handle at once share its position:
	// one that rewinds moves the other's, which then repeats or skips entries,
	// so list a shared handle from one goroutine at a time.
	Rewind bool

	// EndMarked, when set, is the caller's promise that in every directory
	// listed only the last record, if any, has the offset math.MaxInt64, as on
	// ext4. The package does not check it. On Linux a read that ends with that
	// offset, room left for one more record, then ends the listing, which saves
	// the call that would answer nothing. A read that ends otherwise, one that
	// filled the buffer or that a signal cut short, is followed by the next as
	// ever, so a directory without the offset lists in full at no gain.
	//
	// Where the promise does not hold, the entries behind the offset are left
	// out and there is no error. It has to hold for every file system listed:
	// another may be mounted below a directory of ext4. Elsewhere than on Linux
	// it changes nothing.
	EndMarked bool

	// Attributes, when set, has Lend keep of every entry, a directory and a
	// link too, what os.Lstat would tell of it on Windows: its attributes, times
	// and size and its reparse tag, for Listing.Attributes to answer, with Names
	// set or not. The directory's records carry them in any case, so it costs
	// the Lister 40 bytes an entry and no system call. AppendDir and
	// AppendHandle do not heed it, and elsewhere than on Windows it changes
	// nothing.
	Attributes bool

	buf  []byte // what the kernel fills, allocated on first use
	lent lent   // what Lend lends
}

// listers lend the function AppendDir a Lister and its buffer.
var listers = sync.Pool{New: func() any { return new(Lister) }}

func appendDir(dst []Entry, dir *os.File) ([]Entry, error) {
	l := listers.Get().(*Lister)
	defer listers.Put(l)
	return l.appendDir(dst, dir)
}

// op names the call this Lister's errors carry.
func (l *Lister) op() string {
	if l.Names {
		return namesListOp
	}
	return listOp
}

// appendDir lends readAll the directory's descriptor for the length of the
// call, through SyscallConn, which keeps dir from being closed meanwhile.
func (l *Lister) appendDir(dst []Entry, dir *os.File) ([]Entry, error) {
	if dir == nil {
		return dst, &os.PathError{Op: l.op(), Err: os.ErrInvalid}
	}
	conn, err := dir.SyscallConn()
	if err != nil {
		return dst, &os.PathError{Op: l.op(), Path: dir.Name(), Err: err}
	}
	var readErr error
	if err := conn.Control(func(fd uintptr) { dst, readErr = l.read(dst, fd) }); err != nil {
		// Control fails only on a closed file, with poll's "use of closed
		// file", which os reports as ErrClosed.
		return dst, &os.PathError{Op: l.op(), Path: dir.Name(), Err: os.ErrClosed}
	}
	return dst, pathError(readErr, dir.Name(), l.op())
}

func (l *Lister) appendHandle(dst []Entry, fd uintptr, name string) ([]Entry, error) {
	dst, err := l.read(dst, fd)
	return dst, pathError(err, name, l.op())
}

func (l *Lister) read(dst []Entry, fd uintptr) ([]Entry, error) {
	scribble(l, "")
	return readAll(dst, fd, l.buffer(), l.Names, l.Rewind, l.EndMarked)
}

// buffer is the Lister's buffer, made on first use.
func (l *Lister) buffer() []byte {
	if l.buf == nil {
		// Heap-allocated, so 8-byte aligned: every Windows listing class
		// requires it (ERROR_NOACCESS otherwise).
		l.buf = make([]byte, bufferBytes)
	}
	return l.buf
}

func (l *Lister) lend(fd uintptr, name string) (Listing, error) {
	name = scribble(l, name)
	s := &l.lent
	s.begin(fd, name, l.Names)
	text, err := s.read(l)
	if err != nil {
		err = pathError(err, string(s.dir), l.op())
	}
	return Listing{s: s, text: text, recs: s.recs}, err
}

// pathError names the directory in err under op, the listing call; readAll
// returns an *os.PathError of its own for an entry that failed, whose path,
// relative to the directory, is joined to name, and the macOS names-only
// listing returns one with no path under its own call's name.
func pathError(err error, name, op string) error {
	if err == nil {
		return nil
	}
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		pe.Path = filepath.Join(name, pe.Path)
		return pe
	}
	return &os.PathError{Op: op, Path: name, Err: err}
}
