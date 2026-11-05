package frd

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// BenchmarkSortListingInKernelOrder sorts listings, in the order the kernel
// returned them, with the stable sort SortByName uses and with pdqsort. A
// generated directory of 10 and of 1,000 files is listed on every system; so
// are /usr/lib and /System/Library/Frameworks where they can be listed, and
// the directories FRD_SORT_DIRS names (a path list). APFS and ext4 return
// names in hash order, NTFS nearly sorted, tmpfs reversed; each listing's
// path is logged, so a row can be traced to its file system. Two listings of
// the 1,000 names do not depend on the file system: random-1000, a seeded
// shuffle, and reversed-1000. The copy that restores the kernel's order is
// timed with each sort alike.
func BenchmarkSortListingInKernelOrder(b *testing.B) {
	sorts := []struct {
		name string
		sort func([]Entry)
	}{
		{"stable", SortByName},
		{"pdq", func(s []Entry) { slices.SortFunc(s, CompareName) }},
	}
	type listing struct {
		name, path string
		entries    []Entry // the listing itself when path is empty
	}
	var dirs []listing
	for _, files := range []int{10, 1000} {
		dir := b.TempDir()
		for i := range files {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%04d.go", i)), []byte("package p\n"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
		dirs = append(dirs, listing{name: fmt.Sprintf("files=%d", files), path: dir})
	}
	random, reversed := syntheticListings()
	dirs = append(dirs,
		listing{name: "random-1000", entries: random},
		listing{name: "reversed-1000", entries: reversed},
		listing{name: "usr-lib", path: "/usr/lib"},
		listing{name: "frameworks", path: "/System/Library/Frameworks"})
	for _, path := range filepath.SplitList(os.Getenv("FRD_SORT_DIRS")) {
		dirs = append(dirs, listing{name: filepath.Base(path), path: path})
	}
	for _, d := range dirs {
		orig := d.entries
		if d.path != "" {
			f, err := os.Open(d.path)
			if err != nil {
				b.Logf("skipping %s: %v", d.name, err)
				continue
			}
			orig, err = AppendDir(nil, f)
			mustClose(b, f)
			if err != nil {
				b.Logf("skipping %s: %v", d.name, err)
				continue
			}
		}
		runs := 1
		for i := 1; i < len(orig); i++ {
			if orig[i].Name < orig[i-1].Name {
				runs++
			}
		}
		b.Logf("%s (%s): %d entries in %d ascending runs", d.name, cmp.Or(d.path, "synthetic"), len(orig), runs)
		check := slices.Clone(orig)
		SortByName(check)
		for _, s := range sorts {
			b.Run("dir="+d.name+"/sort="+s.name, func(b *testing.B) {
				work := make([]Entry, len(orig))
				copy(work, orig)
				s.sort(work)
				if !slices.Equal(work, check) {
					b.Fatalf("%s sorts differently from SortByName", s.name)
				}
				b.ReportAllocs()
				for b.Loop() {
					copy(work, orig)
					s.sort(work)
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*max(len(orig), 1)), "ns/entry")
			})
		}
	}
}

// BenchmarkSortByNameOnAFreshGoroutine sorts random-1000 on a new goroutine
// per iteration, so each row pays for growing a fresh stack to the sort's
// frame; mergeSort, the smaller frame, is the control. The one allocation per
// iteration is the goroutine's closure, the same in both arms.
func BenchmarkSortByNameOnAFreshGoroutine(b *testing.B) {
	orig, _ := syntheticListings()
	sorts := []struct {
		name string
		sort func([]Entry)
	}{
		{"SortByName", SortByName},
		{"mergeSort", mergeSort},
	}
	for _, s := range sorts {
		b.Run("sort="+s.name, func(b *testing.B) {
			work := make([]Entry, len(orig))
			done := make(chan struct{})
			b.ReportAllocs()
			for b.Loop() {
				go func() { copy(work, orig); s.sort(work); done <- struct{}{} }()
				<-done
			}
		})
	}
}

// syntheticListings returns the 1,000 names file0000.go to file0999.go in a
// seeded shuffle and in descending order.
func syntheticListings() (random, reversed []Entry) {
	names := make([]string, 1000)
	for i := range names {
		names[i] = fmt.Sprintf("file%04d.go", i)
	}
	random = entriesNamed(names)
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(random), func(i, j int) { random[i], random[j] = random[j], random[i] })
	reversed = entriesNamed(names)
	slices.Reverse(reversed)
	return random, reversed
}
