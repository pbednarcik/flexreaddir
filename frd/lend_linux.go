package frd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// direntLeast is the least a linux_dirent64 record takes, padded to eight.
const direntLeast = (direntHeader + 2 + 7) &^ 7

// read reads the directory to its end into one buffer, l's until its records
// outgrow it, and returns that buffer, the text of s's entries.
func (s *lent) read(l *Lister) ([]byte, error) {
	buf, fd := l.buffer(), int(s.fd)
	if err := toStart(fd, l.Rewind); err != nil {
		return buf, err
	}
	if s.text != nil {
		buf = s.text
	}
	for {
		if len(buf)-textSlack-s.used < textRoom {
			if err := s.grow(buf, direntLeast); err != nil {
				return buf, err
			}
			buf = s.text
		}
		// syscall's getdents64, whose call takes its arguments in registers.
		n, err := syscall.ReadDirent(fd, buf[s.used:len(buf)-textSlack])
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			return buf, err
		}
		s.recs = slices.Grow(s.recs, n/direntLeast)
		from := len(s.recs)
		unknown, err := s.addDirents(buf, s.used, s.used+n)
		if unknown {
			if serr := s.settle(from, buf, s.typeOf); serr != nil {
				err = serr
			}
		}
		if err != nil {
			return buf, err
		}
		s.used += n
		if l.EndMarked && s.ended(buf) {
			return buf, nil
		}
	}
}

// ended is ended for the read that buf[:s.used], records from its first byte on,
// ends with. It looks on from the last entry kept, for behind that may lie ".",
// ".." or a name removed since.
func (s *lent) ended(buf []byte) bool {
	at := 0
	if last := len(s.recs) - 1; last >= 0 {
		at = int(s.recs[last].off) - direntHeader
	}
	return ended(buf[at:s.used], len(buf)-textSlack-s.used)
}

// typeOf fills in e the type of name, NUL after it, following no link.
func (s *lent) typeOf(name []byte, e *Entry) (bool, error) {
	var stx unix.Statx_t
	err := statx(int(s.fd), name, &stx, unix.STATX_TYPE)
	if errors.Is(err, syscall.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, &os.PathError{Op: "statx", Path: string(name), Err: err}
	}
	fillStat(e, &stx, true)
	return true, nil
}

// stat fills e, the regular file of r, by a statx of its name where the kernel
// wrote it, its NUL after it. The call is made here by package syscall, whose
// functions take their arguments in registers where unix's do not. What it does
// not answer is statx's to settle.
func (s *lent) stat(text []byte, r lentName, e *Entry) error {
	name := text[r.off:][:r.size]
	if !noStatx.Load() {
		_, _, errno := syscall.Syscall6(unix.SYS_STATX, s.fd, uintptr(unsafe.Pointer(&name[0])),
			statxFlags, statxMask, uintptr(unsafe.Pointer(&s.stx)), 0)
		if errno == 0 {
			fillStat(e, &s.stx, false)
			return nil
		}
	}
	if err := statx(int(s.fd), name, &s.stx, statxMask); err != nil {
		// Join answers its one part as it is where the directory has no name.
		return &os.PathError{Op: "statx", Path: filepath.Join(string(s.dir), string(name)), Err: err}
	}
	fillStat(e, &s.stx, false)
	return nil
}

// handle is the directory a lent listing is of, and what the kernel writes its
// files' stats to: one buffer for every Stat, so that none clears its own and
// no two may run at once.
type handle struct {
	fd  uintptr
	stx unix.Statx_t
}
