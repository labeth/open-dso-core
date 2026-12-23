//go:build !linux

// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package main

import "errors"

// mapPage maps a framebuffer: Linux only.
// TRLC-LINKS: REQ-DSO-021
func mapPage(string, int) (page []byte, done func(), err error) {
	return nil, nil, errors.New("a framebuffer needs Linux")
}
