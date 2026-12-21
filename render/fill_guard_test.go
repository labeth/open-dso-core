//go:build linux

// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"syscall"
	"testing"
	"unsafe"
)

// TestFillAtPageEdges fills every short length against an unmapped page at
// either end: a store past the run faults.
// TRLC-LINKS: REQ-DSO-021
func TestFillAtPageEdges(t *testing.T) {
	page := syscall.Getpagesize()
	m, err := syscall.Mmap(-1, 0, 3*page, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Munmap(m) }()
	for _, g := range [][]byte{m[:page], m[2*page:]} {
		if err := syscall.Mprotect(g, syscall.PROT_NONE); err != nil {
			t.Fatal(err)
		}
	}
	px := unsafe.Slice((*uint16)(unsafe.Pointer(&m[page])), page/2)
	for n := 1; n <= 200; n++ {
		for _, run := range [][]uint16{px[:n], px[len(px)-n:]} {
			clear(px)
			fill16(&run[0], n, 0xa55a)
			lit := 0
			for _, c := range px {
				if c == 0xa55a {
					lit++
				}
			}
			if lit != n || run[0] != 0xa55a || run[n-1] != 0xa55a {
				t.Fatalf("%d pixels: %d written", n, lit)
			}
		}
	}
}
