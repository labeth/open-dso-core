// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// mapPage maps the first n bytes of the framebuffer at path; done puts back
// what they held and unmaps them. A framebuffer of another shape is refused.
// TRLC-LINKS: REQ-DSO-021
func mapPage(path string, n int) (page []byte, done func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // the path the user names
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }() // the mapping holds its own reference
	const getVar = 0x4600            // FBIOGET_VSCREENINFO
	var v [160]byte
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), getVar, uintptr(unsafe.Pointer(&v[0]))); e != 0 { //nolint:gosec // the ioctl fills the buffer by address
		return nil, nil, fmt.Errorf("%s is no framebuffer: %w", path, e)
	}
	w, h, bpp := binary.LittleEndian.Uint32(v[0:]), binary.LittleEndian.Uint32(v[4:]), binary.LittleEndian.Uint32(v[24:])
	if w != 1024 || h < 600 || bpp != 32 {
		return nil, nil, fmt.Errorf("%s is %dx%d with %d bits a pixel, want 1024x600 with 32", path, w, h, bpp)
	}
	page, err = syscall.Mmap(int(f.Fd()), 0, n, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, nil, fmt.Errorf("mmap %s: %w", path, err)
	}
	was := append([]byte(nil), page...)
	return page, func() {
		copy(page, was)
		_ = syscall.Munmap(page)
	}, nil
}
