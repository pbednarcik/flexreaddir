//go:build darwin || linux || windows

package frd

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// BenchmarkLend lists one directory again and again on one handle, lent and
// as entries: names and types alone, with the stamps of every file, and in
// name order. Each row reads every entry's name length and type once. The
// Lister and the entries are reused, as a tree walker reuses them.
func BenchmarkLend(b *testing.B) {
	for _, files := range []int{3, 20, 1000, 50000} {
		dir := b.TempDir()
		for i := range files {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%06d.go", i)), nil, 0o644); err != nil {
				b.Fatal(err)
			}
		}
		fd := openRaw(b, dir)
		b.Cleanup(func() { mustCloseRaw(b, fd) })
		run := func(name string, names bool, list func(*Lister) (int, error)) {
			b.Run(fmt.Sprintf("files=%d/%s", files, name), func(b *testing.B) {
				l := Lister{Names: names, Rewind: true}
				if _, err := list(&l); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if n, err := list(&l); err != nil || n != files {
						b.Fatalf("%d entries, %v; want %d", n, err, files)
					}
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*files), "ns/entry")
			})
		}
		var entries []Entry
		handle := func(sorted bool) func(*Lister) (int, error) {
			return func(l *Lister) (n int, err error) {
				entries, err = l.AppendHandle(entries[:0], fd, dir)
				if sorted {
					SortByName(entries)
				}
				for i := range entries {
					if entries[i].Type.IsRegular() && entries[i].Name != "" {
						n++
					}
				}
				return n, err
			}
		}
		lend := func(sorted bool) func(*Lister) (int, error) {
			return func(l *Lister) (n int, err error) {
				ls, err := l.Lend(fd, dir)
				if sorted {
					ls.SortByName()
				}
				for i := range ls.Len() {
					if ls.Type(i).IsRegular() && ls.Name(i) != "" {
						n++
					}
				}
				return n, err
			}
		}
		stats := func(l *Lister) (n int, err error) {
			ls, err := l.Lend(fd, dir)
			for i := range ls.Len() {
				e, err := ls.Stat(i)
				if err != nil {
					return n, err
				}
				if e.Type.IsRegular() && e.ModTimeNanos != 0 {
					n++
				}
			}
			return n, err
		}
		run("names/handle", true, handle(false))
		run("names/lend", true, lend(false))
		run("sorted/handle", true, handle(true))
		run("sorted/lend", true, lend(true))
		run("stamps/handle", false, handle(false))
		run("stamps/lend", false, stats)
		run("stamps/lend-unasked", false, lend(false))
	}
}

// BenchmarkLendDirents is the user-space cost of one buffer of 1,000 Linux
// records lent, with no system call in the loop; BenchmarkParseDirents is the
// same buffer as entries.
func BenchmarkLendDirents(b *testing.B) {
	var buf []byte
	for i := range 1000 {
		buf = append(buf, dirent(fmt.Sprintf("file%04d.go", i), dtRegular)...)
	}
	n := len(buf)
	buf = roomy(buf)
	var s lent
	b.SetBytes(int64(n))
	b.ReportAllocs()
	for b.Loop() {
		s.recs = s.recs[:0]
		if _, err := s.addDirents(buf, 0, n); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLendFullInfo is the same of 1,000 FILE_ID_EXTD_DIR_INFO records;
// BenchmarkParseFullInfo is them as entries.
func BenchmarkLendFullInfo(b *testing.B) {
	var rs []finfo
	for i := range 1000 {
		rs = append(rs, finfo{name: fmt.Sprintf("file%04d.go", i), attrs: 0x20, size: 10, writeTime: unixFiletime(1700000000, 0)})
	}
	buf := finfos(rs...)
	var s lent
	var text []byte
	b.SetBytes(int64(len(buf)))
	b.ReportAllocs()
	for b.Loop() {
		s.recs = s.recs[:0]
		var err error
		if text, err = s.addFullInfos(text[:0], buf, idExtdDirInfo, false, false); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLendRecords is the same of 1,000 macOS attribute records;
// BenchmarkParseRecords is them as entries. The copy that restores the
// headers the stamps are written over is timed with it.
func BenchmarkLendRecords(b *testing.B) {
	var rs []rec
	for i := range 1000 {
		rs = append(rs, rec{common: every, file: attrDataLength, name: fmt.Sprintf("file%04d.go", i), objtype: typeRegular, sec: 1700000000, size: 10})
	}
	orig := records(rs...)
	buf := slices.Clone(orig)
	var s lent
	b.SetBytes(int64(len(buf)))
	b.ReportAllocs()
	for b.Loop() {
		copy(buf, orig)
		s.recs = s.recs[:0]
		if _, err := s.addRecords(buf, 0, len(rs), keepIDs); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSortLent sorts names in a seeded shuffle, lent and as entries; the
// copy that restores the shuffle is timed with each.
func BenchmarkSortLent(b *testing.B) {
	for _, n := range []int{3, 10, 20, 100, 1000, 50000} {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("file%06d.go", i)
		}
		rand.New(rand.NewPCG(1, 2)).Shuffle(n, func(i, j int) { names[i], names[j] = names[j], names[i] })
		b.Run(fmt.Sprintf("names=%d/entries", n), func(b *testing.B) {
			orig := entriesNamed(names)
			work := make([]Entry, n)
			b.ReportAllocs()
			for b.Loop() {
				copy(work, orig)
				SortByName(work)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/entry")
		})
		b.Run(fmt.Sprintf("names=%d/lent", n), func(b *testing.B) {
			text, orig := lentNames(names)
			work := make([]lentName, n)
			s := lent{pairs: make([]sortPair, 2*n)}
			b.ReportAllocs()
			for b.Loop() {
				copy(work, orig)
				s.sort(text, work)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/entry")
		})
	}
}
