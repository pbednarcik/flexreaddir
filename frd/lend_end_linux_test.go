package frd

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

// TestEnded: only the end's offset with room for one more record ends a listing.
func TestEnded(t *testing.T) {
	for _, c := range []struct {
		off  uint64
		room int
		want bool
	}{
		{math.MaxInt64, direntMost, true},
		{math.MaxInt64, direntMost - 1, false},
		{math.MaxInt64 - 1, 1 << 16, false},
		{math.MaxInt32, 1 << 16, false},
		{math.MaxUint64, 1 << 16, false},
		{0, 1 << 16, false},
	} {
		rec := make([]byte, 24)
		binary.NativeEndian.PutUint64(rec[8:], c.off)
		if got := ended(rec, c.room); got != c.want {
			t.Errorf("ended(offset %#x, room %d) = %v, want %v", c.off, c.room, got, c.want)
		}
	}
}

// TestEndMarkedListsAll: with EndMarked a listing holds what it holds without,
// from an empty directory to one of many reads, and leaves the descriptor where
// the next read finds nothing.
func TestEndMarkedListsAll(t *testing.T) {
	for _, n := range []int{0, 1, 3, 700, 5000} {
		dir := t.TempDir()
		for i := range n {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("a-name-of-some-length-%05d", i)), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, way := range []string{"Lend", "AppendHandle"} {
			var lists [2][]string
			for i, marked := range []bool{false, true} {
				fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
				if err != nil {
					t.Fatal(err)
				}
				l := &Lister{Names: true, EndMarked: marked}
				if way == "Lend" {
					ls, err := l.Lend(uintptr(fd), dir)
					if err != nil {
						t.Fatal(err)
					}
					for e := range ls.Len() {
						lists[i] = append(lists[i], string([]byte(ls.Name(e))))
					}
				} else {
					es, err := l.AppendHandle(nil, uintptr(fd), dir)
					if err != nil {
						t.Fatal(err)
					}
					for _, e := range es {
						lists[i] = append(lists[i], e.Name)
					}
				}
				if left, err := unix.Getdents(fd, make([]byte, 4096)); left != 0 || err != nil {
					t.Errorf("%s, %d files, EndMarked %v: %d bytes left, %v", way, n, marked, left, err)
				}
				if err := unix.Close(fd); err != nil {
					t.Fatal(err)
				}
			}
			if len(lists[0]) != n || !slices.Equal(lists[0], lists[1]) {
				t.Errorf("%s: %d files, %d listed without EndMarked and %d with it", way, n, len(lists[0]), len(lists[1]))
			}
		}
	}
}

// TestExt4MarksTheEnd: what EndMarked says of ext4 holds of the one the test runs
// on: whatever the buffer, a listing's last record has the end's offset and no
// record before it does.
func TestExt4MarksTheEnd(t *testing.T) {
	var st unix.Statfs_t
	if err := unix.Statfs(t.TempDir(), &st); err != nil {
		t.Fatal(err)
	}
	if uint32(st.Type) != unix.EXT4_SUPER_MAGIC {
		t.Skipf("the temporary directory is on a file system of type %#x", st.Type)
	}
	for _, n := range []int{0, 1, 3, 700, 5000} {
		dir := t.TempDir()
		for i := range n {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("a-name-of-some-length-%05d", i)), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, size := range []int{direntMost, 4096, 1 << 16} {
			fd := openRaw(t, dir)
			var offsets []uint64
			for buf := make([]byte, size); ; {
				got, err := unix.Getdents(int(fd), buf)
				if err != nil {
					t.Fatal(err)
				}
				if got == 0 {
					break
				}
				for at := 0; at < got; at += int(binary.NativeEndian.Uint16(buf[at+16:])) {
					offsets = append(offsets, binary.NativeEndian.Uint64(buf[at+8:]))
				}
			}
			if err := closeRaw(fd); err != nil {
				t.Fatal(err)
			}
			if at := slices.Index(offsets, math.MaxInt64); len(offsets) != n+2 || at != n+1 {
				t.Errorf("%d files, %d bytes a read: the end's offset is first on record %d of %d, want the last of %d", n, size, at, len(offsets), n+2)
			}
		}
	}
}
