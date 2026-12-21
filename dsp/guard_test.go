//go:build linux

// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import (
	"math/rand"
	"slices"
	"syscall"
	"testing"
	"unsafe"
)

// guarded is n bytes between two unmapped pages, its end or its start
// against one: a kernel that reads or writes past its slice faults.
// TRLC-LINKS: REQ-DSO-017
func guarded(t *testing.T, n int, atEnd bool) []byte {
	t.Helper()
	page := syscall.Getpagesize()
	size := (n+page-1)/page*page + 2*page
	m, err := syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Munmap(m) })
	for _, g := range [][]byte{m[:page], m[size-page:]} {
		if err := syscall.Mprotect(g, syscall.PROT_NONE); err != nil {
			t.Fatal(err)
		}
	}
	if atEnd {
		return m[size-page-n : size-page : size-page]
	}
	return m[page : page+n : page+n]
}

// asWords is b's bytes as words of T.
// TRLC-LINKS: REQ-DSO-017
func asWords[T uint16 | int32](b []byte) []T {
	var z T
	return unsafe.Slice((*T)(unsafe.Pointer(&b[0])), len(b)/int(unsafe.Sizeof(z)))
}

// TestBlocksAtPageEdges runs the 8-bit kernels on every length up to a few
// vectors, the slices against unmapped pages, against plain loops.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-096
func TestBlocksAtPageEdges(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	const most = 200
	for _, atEnd := range []bool{true, false} {
		src, dst := guarded(t, most, atEnd), guarded(t, most, atEnd)
		cut := func(b []byte, n int) []byte {
			if atEnd {
				return b[len(b)-n:]
			}
			return b[:n:n]
		}
		for n := 1; n <= most; n++ {
			s := cut(src, n)
			for i := range s {
				s[i] = uint8(rng.Intn(256))
			}
			if lo, hi := MinMax8(s); lo != slices.Min(s) || hi != slices.Max(s) {
				t.Fatalf("MinMax8 of %d: %d..%d", n, lo, hi)
			}
			sum := 0
			for _, v := range s {
				sum += int(v)
			}
			if n%32 == 0 {
				if got := sumU8Block(&s[0], n); int(got) != sum {
					t.Fatalf("sumU8Block of %d: %d, want %d", n, got, sum)
				}
				d := cut(dst, n)
				for shift := -254; shift <= 254; shift++ {
					if shift == 0 {
						continue
					}
					shiftU8Block(&d[0], &s[0], n, shift)
					for i, v := range s {
						if want := uint8(min(max(int(v)+shift, 0), 255)); d[i] != want {
							t.Fatalf("shiftU8Block of %d by %d: [%d] %d, want %d", n, shift, i, d[i], want)
						}
					}
				}
			}
		}
	}
	// The longest block one call sums: all 255s must not pass a lane.
	big := slices.Repeat([]uint8{255}, sumChunk)
	if got := sumU8Block(&big[0], len(big)); got != 255*sumChunk {
		t.Fatalf("sumU8Block of 1<<20 255s: %d", got)
	}
}

// TestSpansAtPageEdges runs the span kernels with every array against an
// unmapped page: spans of every length at the record's two ends, and random
// ones.
// TRLC-LINKS: REQ-DSO-017
func TestSpansAtPageEdges(t *testing.T) {
	rng := rand.New(rand.NewSource(8))
	const n, cols = 300, 150
	for _, atEnd := range []bool{true, false} {
		s8, s16 := guarded(t, n, atEnd), asWords[uint16](guarded(t, 2*n, atEnd))
		lo, hi := asWords[int32](guarded(t, 4*cols, atEnd)), asWords[int32](guarded(t, 4*cols, atEnd))
		mn8, mx8 := guarded(t, cols, atEnd), guarded(t, cols, atEnd)
		mn16, mx16 := asWords[uint16](guarded(t, 2*cols, atEnd)), asWords[uint16](guarded(t, 2*cols, atEnd))
		for round := range 60 {
			for i := range s8 {
				s8[i], s16[i] = uint8(rng.Intn(256)), uint16(rng.Intn(65536))
			}
			for x := range cols {
				switch round % 3 {
				case 0: // ends at the record's end
					lo[x], hi[x] = int32(n-1-x), n-1
				case 1: // starts at its start
					lo[x], hi[x] = 0, int32(x)
				default:
					a, b := int32(rng.Intn(n)), int32(rng.Intn(n))
					lo[x], hi[x] = min(a, b), max(a, b)
				}
			}
			for _, k := range []int{cols, 1, rng.Intn(cols)} {
				l, h := lo[cols-k:], hi[cols-k:]
				MinMax8Spans(s8, l, h, mn8[cols-k:], mx8[cols-k:])
				MinMax16Spans(s16, l, h, mn16[cols-k:], mx16[cols-k:])
				for x := range k {
					w8, w16 := s8[l[x]:h[x]+1], s16[l[x]:h[x]+1]
					if g, w := [2]uint8{mn8[cols-k+x], mx8[cols-k+x]}, [2]uint8{slices.Min(w8), slices.Max(w8)}; g != w {
						t.Fatalf("8-bit span %d..%d: %v, want %v", l[x], h[x], g, w)
					}
					if g, w := [2]uint16{mn16[cols-k+x], mx16[cols-k+x]}, [2]uint16{slices.Min(w16), slices.Max(w16)}; g != w {
						t.Fatalf("16-bit span %d..%d: %v, want %v", l[x], h[x], g, w)
					}
				}
			}
		}
	}
}

// TestSpansRefuseBadBounds holds the Go checks in front of the kernels.
// TRLC-LINKS: REQ-DSO-017
func TestSpansRefuseBadBounds(t *testing.T) {
	for _, b := range [][2]int32{{-1, 3}, {0, 10}, {5, 4}, {-5, -2}, {1 << 30, 1<<30 + 1}} {
		for name, run := range map[string]func(){
			"8":  func() { MinMax8Spans(make([]uint8, 10), b[:1], b[1:], make([]uint8, 1), make([]uint8, 1)) },
			"16": func() { MinMax16Spans(make([]uint16, 10), b[:1], b[1:], make([]uint16, 1), make([]uint16, 1)) },
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s-bit spans took %v of 10 samples", name, b)
					}
				}()
				run()
			}()
		}
	}
}
