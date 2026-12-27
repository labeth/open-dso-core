// ENGMODEL-OWNER-UNIT: 

package simdemo

import (
	"testing"
	"testing/synctest"
	"time"
)

// Of pictures that come close together the page gets the first and, once its
// time has come, the last: a display that then holds still is shown as it is.
// TRLC-LINKS: REQ-DSO-298
func TestLastPictureIsShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got []byte
		p := Pictures{Show: func(rgba []byte, _, _ int) { got = append(got, rgba[0]) }}
		pic := []byte{1}
		for i := range 5 {
			pic[0] = byte(i + 1)
			p.Present(pic, 1, 1)
			time.Sleep(time.Millisecond)
		}
		pic[0] = 99 // the display draws on in its own memory
		if string(got) != "\x01" {
			t.Fatalf("at once: %v", got)
		}
		time.Sleep(presentEvery)
		if string(got) != "\x01\x05" {
			t.Fatalf("shown %v, want the first and the last", got)
		}
		time.Sleep(time.Second)
		p.Present([]byte{7}, 1, 1)
		if string(got) != "\x01\x05\x07" {
			t.Fatalf("shown %v, want one after a pause at once", got)
		}
	})
}
