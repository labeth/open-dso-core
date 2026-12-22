// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

// filler sets a value's fields from a byte stream, zeros once it runs out:
// every field of every nested struct by reflection, so one added to a wire
// struct is filled here, and missed by the hand-written encoder, unasked.
type filler struct {
	t    testing.TB
	data []byte
}

// TRLC-LINKS: REQ-DSO-163
func (s *filler) byte() byte {
	if len(s.data) == 0 {
		return 0
	}
	b := s.data[0]
	s.data = s.data[1:]
	return b
}

// TRLC-LINKS: REQ-DSO-163
func (s *filler) bits() uint64 {
	var b [8]byte
	for i := range b {
		b[i] = s.byte()
	}
	return binary.LittleEndian.Uint64(b[:])
}

// floats beside encoding/json's thresholds between its two notations, the
// signed zero, the subnormals and the largest.
var floats = []float64{
	math.Copysign(0, -1), 1e-6, math.Nextafter(1e-6, 0), 1e21, math.Nextafter(1e21, 0), -1e21, 1e-9, 1e-10, 1e-100,
	math.SmallestNonzeroFloat64, math.MaxFloat64, 0.1, 1.0 / 3, 25, -0.05, 2e-9,
}

// texts need every escape encoding/json writes.
var texts = []string{"edge", `"\`, "<a href='x'>&", "\x00\x1f\x7f\b\f\n\r\t", "\u2028\u2029µ\U0001F600", "a\xffb\xc3", "\xed\xa0\x80"}

// TRLC-LINKS: REQ-DSO-163
func (s *filler) fill(v reflect.Value) {
	if v.Kind() == reflect.Struct {
		for i := range v.NumField() {
			if tag := v.Type().Field(i).Tag.Get("json"); tag != "-" {
				s.fill(v.Field(i))
			}
		}
		return
	}
	how := s.byte()
	if how&1 == 0 {
		return // zero: what omitempty looks at
	}
	switch v.Kind() { //nolint:exhaustive // the kinds the wire uses; any other fails
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int16, reflect.Int64:
		v.SetInt(int64(s.bits()))
	case reflect.Uint8, reflect.Uint32, reflect.Uint64:
		v.SetUint(s.bits() & (1<<v.Type().Bits() - 1))
	case reflect.Float64:
		if how&2 == 0 {
			v.SetFloat(floats[int(how>>2)%len(floats)])
		} else {
			v.SetFloat(math.Float64frombits(s.bits())) // NaN and the infinities among them
		}
	case reflect.String:
		if how&2 == 0 {
			v.SetString(texts[int(how>>2)%len(texts)])
			return
		}
		n := min(int(how>>2), len(s.data))
		v.SetString(string(s.data[:n]))
		s.data = s.data[n:]
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		s.fill(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), int(how>>1)%4, 4))
		for i := range v.Len() {
			s.fill(v.Index(i))
		}
	case reflect.Array:
		for i := range v.Len() {
			s.fill(v.Index(i))
		}
	default:
		s.t.Fatalf("no filler for %v: the wire structs have a kind the hand-written encoder was not checked for", v.Type())
	}
}

// checkJSON compares the hand-written encoders with encoding/json on headers
// filled from data: the same bytes, or an error from both. It reports whether
// both headers were encoded.
// TRLC-LINKS: REQ-DSO-163
func checkJSON(tb testing.TB, data []byte) (encoded bool) {
	tb.Helper()
	encoded = true
	compare := func(got []byte, gotErr error, v any) {
		tb.Helper()
		want, wantErr := json.Marshal(v)
		if (gotErr != nil) != (wantErr != nil) {
			tb.Fatalf("%T: error %v, encoding/json's %v", v, gotErr, wantErr)
		}
		encoded = encoded && wantErr == nil
		if wantErr == nil && !bytes.Equal(got, want) {
			tb.Fatalf("%T:\n got %s\nwant %s", v, got, want)
		}
	}
	var h FrameHeader
	(&filler{tb, data}).fill(reflect.ValueOf(&h).Elem())
	got, err := appendFrameHeaderJSON(nil, &h)
	compare(got, err, &h)

	var r FrameReply
	(&filler{tb, data}).fill(reflect.ValueOf(&r).Elem())
	got, err = appendFrameReplyJSON(nil, &r)
	compare(got, err, &r)
	return encoded
}

// TestFrameJSONMatchesStd compares the hand-written header encoders with
// encoding/json over random headers: each field set and unset, in every mix.
// A field added to a wire struct, renamed, moved or tagged anew without the
// encoder fails here.
// TRLC-LINKS: REQ-DSO-163
func TestFrameJSONMatchesStd(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	data := make([]byte, 4096)
	finite := 0
	for range 3000 {
		for i := range data {
			data[i] = byte(rng.Uint32())
		}
		if checkJSON(t, data) {
			finite++
		}
	}
	if finite < 1000 {
		t.Fatalf("only %d of 3000 headers were encoded", finite)
	}
}

// FuzzFrameJSON is TestFrameJSONMatchesStd from the fuzzer's bytes.
// TRLC-LINKS: REQ-DSO-163
func FuzzFrameJSON(f *testing.F) {
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{1}, 512))
	f.Add(bytes.Repeat([]byte{3, 5, 0, 9}, 512))
	f.Fuzz(func(t *testing.T, data []byte) { checkJSON(t, data) })
}
