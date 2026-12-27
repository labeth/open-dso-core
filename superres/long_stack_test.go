// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES

package superres

import (
	"reflect"
	"testing"
)

// held is the bytes the slices reached from v take.
// TRLC-LINKS: REQ-DSO-141
func held(v reflect.Value) (n int) {
	switch v.Kind() { //nolint:exhaustive // the others hold nothing
	case reflect.Pointer:
		if !v.IsNil() {
			n = held(v.Elem())
		}
	case reflect.Struct:
		for _, f := range v.Fields() {
			n += held(f)
		}
	case reflect.Array:
		for i := range v.Len() {
			n += held(v.Index(i))
		}
	case reflect.Slice:
		n = v.Cap() * int(v.Type().Elem().Size())
	}
	return n
}

// A stack of a fast signal that runs for an hour takes no more memory than one
// just started.
// TRLC-LINKS: REQ-DSO-141
func TestALongStackStaysItsSize(t *testing.T) {
	sig := make([]uint8, 1024)
	for i := range sig {
		sig[i] = 80
		if i%64 < 32 {
			sig[i] = 180
		}
	}
	st := New(len(sig), 1)
	if !st.SeedRefGate(sig, sig, -1, 128, 192) {
		t.Fatal("no gate")
	}
	feed := func(hits int) int {
		for st.Hits < hits {
			if frames := st.Frames; st.Feed(sig, sig, -1) == "" || st.Frames == frames {
				t.Fatal("a frame was not stacked")
			}
		}
		return held(reflect.ValueOf(st))
	}
	if was, now := feed(1000), feed(100000); now != was {
		t.Errorf("%d bytes after a thousand hits, %d after a hundred thousand", was, now)
	}
}
