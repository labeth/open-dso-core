// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package shape

import (
	"math"
	"reflect"
	"testing"
)

// refWindow is the reference Window implementation for parity checks.
// TRLC-LINKS: REQ-DSO-163
func refWindow(sig []uint8, valid, winCols int, edgeX float64, interp bool, n int, posFrac float64) []int16 {
	out := make([]int16, n)
	if valid < 1 {
		for x := range out {
			out[x] = -1
		}
		return out
	}
	win := min(winCols, valid)
	xc := edgeX
	if !(xc >= 0) {
		xc = float64(valid)/2 + (posFrac-0.5)*float64(win)
	}
	left := xc - float64(win)*posFrac
	at := func(x int) float64 {
		pos := left + float64(x)*float64(win)/float64(n)
		if !(pos >= 0) {
			pos = 0
		} else if pos > float64(valid-1) {
			pos = float64(valid - 1)
		}
		return pos
	}
	if !interp {
		for x := range out {
			out[x] = int16(sig[int(at(x))])
		}
		return out
	}
	for x := range out {
		pos := at(x)
		i := int(pos)
		frac := pos - float64(i)
		v := float64(sig[i])
		if i+1 < valid {
			v = v*(1-frac) + float64(sig[i+1])*frac
		}
		out[x] = int16(math.Round(v))
	}
	return out
}

// refResampleEnv is the reference ResampleEnv implementation for parity checks.
// TRLC-LINKS: REQ-DSO-163
func refResampleEnv(v []uint8, envCols, n int) []int16 {
	out := make([]int16, n)
	for x := range n {
		c := x * envCols / n
		if c < len(v) {
			out[x] = int16(v[c])
		}
	}
	return out
}

// refCoupleQ8 is the reference CoupleQ8 implementation for parity checks.
// TRLC-LINKS: REQ-DSO-163
func refCoupleQ8(src []uint16, cpl int) []uint16 {
	out := append([]uint16(nil), src...)
	if cpl == CouplingDC {
		return out
	}
	if cpl == CouplingGND {
		for i := range out {
			out[i] = 32768
		}
		return out
	}
	var sum uint64
	for _, v := range src {
		sum += uint64(v)
	}
	mean := float64(sum) / float64(len(src))
	for i, v := range src {
		out[i] = uint16(math.Max(0, math.Min(65535, math.Round(float64(v)-mean+32768))))
	}
	return out
}

// TestWindowParity checks Window against the reference implementation across
// exact-step, rail-clamped, single-sample, empty, and non-finite inputs.
// TRLC-LINKS: REQ-DSO-163
func TestWindowParity(t *testing.T) {
	sig := make([]uint8, 2048)
	for i := range sig {
		sig[i] = uint8((i*37 + 13) & 0xff)
	}
	cases := []struct {
		name    string
		valid   int
		winCols int
		edgeX   float64
		interp  bool
		n       int
		posFrac float64
	}{
		{"empty", 0, 100, 50, false, 64, 0.5},
		{"one-sample", 1, 100, 0, true, 64, 0.5},
		{"nearest-centred", 2048, 1000, 1024, false, 800, 0.5},
		{"interp-centred", 2048, 1000, 1024.37, true, 800, 0.5},
		{"nearest-left-rail", 2048, 2048, 200, false, 800, 0.5},
		{"interp-left-rail", 2048, 2048, 200.25, true, 800, 0.5},
		{"nearest-right-rail", 2048, 2048, 1900, false, 800, 0.5},
		{"interp-right-rail", 2048, 2048, 1900.75, true, 800, 0.5},
		{"no-edge-10pct", 1000, 1000, -1, false, 100, 0.1},
		{"nan-edge", 1000, 500, math.NaN(), true, 100, 0.5},
		{"neginf-edge", 1000, 500, math.Inf(-1), false, 100, 0.5},
		{"posinf-edge", 1000, 500, math.Inf(1), true, 100, 0.5},
		{"nan-posfrac", 1000, 500, 500, true, 100, math.NaN()},
		{"zero-win", 1000, 0, 500, true, 64, 0.5},
		{"zero-n", 1000, 500, 500, true, 0, 0.5},
		{"deep-exact", 2000, 1000, 1000, true, 800, 0.5},
		{"non-exact-step-interp", 2048, 1000, 1024.2, true, 777, 0.3},
		{"non-exact-step-nearest", 2048, 1000, 1024.2, false, 777, 0.3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := refWindow(sig, tc.valid, tc.winCols, tc.edgeX, tc.interp, tc.n, tc.posFrac)
			got := Window(sig, tc.valid, tc.winCols, tc.edgeX, tc.interp, tc.n, tc.posFrac)
			if !reflect.DeepEqual(got, want) {
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("col %d: got %d, want %d", i, got[i], want[i])
					}
				}
			}
		})
	}
}

// TestResampleEnvParity checks ResampleEnv against integer division for every
// ratio shape including shorter input slices and zero columns.
// TRLC-LINKS: REQ-DSO-163
func TestResampleEnvParity(t *testing.T) {
	v := make([]uint8, 1023)
	for i := range v {
		v[i] = uint8((i*29 + 7) & 0xff)
	}
	for _, tc := range []struct {
		vLen, envCols, n int
	}{
		{800, 800, 800},
		{800, 800, 400},
		{800, 800, 1200},
		{1023, 1023, 777},
		{500, 800, 800},
		{0, 800, 100},
		{800, 0, 100},
		{800, 800, 0},
		{10, 4096, 64},
		{1000, 1000, 4096},
	} {
		want := refResampleEnv(v[:tc.vLen], tc.envCols, tc.n)
		got := ResampleEnv(v[:tc.vLen], tc.envCols, tc.n)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("vLen=%d envCols=%d n=%d mismatch", tc.vLen, tc.envCols, tc.n)
		}
	}
}

// TestCoupleQ8Parity checks CoupleQ8 against the floating-point reference
// including exact half-integer means, clamping at 0 and 65535, and empty slices.
// TRLC-LINKS: REQ-DSO-163
func TestCoupleQ8Parity(t *testing.T) {
	cases := [][]uint16{
		nil,
		{},
		{0},
		{65535},
		{0, 1},             // mean = 0.5
		{32768, 32769},     // mean = 32768.5
		{32767, 32768},     // mean = 32767.5
		{65534, 65535},     // mean = 65534.5
		{0, 65535},         // mean = 32767.5 (hits both rails)
		{0, 0, 0, 65535},   // low mean, clips high
		{0, 65535, 65535},  // high mean, clips low
		{32768, 32768},     // delta == 0
		{1000, 2000, 3001}, // fractional mean
	}
	large := make([]uint16, 4096)
	for i := range large {
		large[i] = uint16((i*131 + 17) & 0xffff)
	}
	cases = append(cases, large)
	for idx, src := range cases {
		for _, cpl := range []int{CouplingDC, CouplingAC, CouplingGND} {
			want := refCoupleQ8(src, cpl)
			got := CoupleQ8(src, cpl)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("case %d cpl %d: got %v, want %v", idx, cpl, got, want)
			}
		}
	}
}

// TestIntoVariantsParity checks the destination-reusing *Into helpers with
// dirty backing buffers and in-place aliasing.
// TRLC-LINKS: REQ-DSO-163
func TestIntoVariantsParity(t *testing.T) {
	sig := make([]uint8, 1024)
	for i := range sig {
		sig[i] = uint8((i*41 + 9) & 0xff)
	}
	dirtyU8 := make([]uint8, 900)
	for i := range dirtyU8 {
		dirtyU8[i] = 0xAA
	}
	dirtyI16 := make([]int16, 900)
	for i := range dirtyI16 {
		dirtyI16[i] = -777
	}
	for _, interp := range []bool{false, true} {
		want := Window(sig, 1024, 1000, 300.25, interp, 800, 0.5)
		gotI16 := WindowInto(dirtyI16, sig, 1024, 1000, 300.25, interp, 800, 0.5)
		if !reflect.DeepEqual(gotI16, want) {
			t.Fatalf("WindowInto interp=%v mismatch", interp)
		}
		gotU8 := WindowU8Into(dirtyU8, sig, 1024, 1000, 300.25, interp, 800, 0.5)
		for i, w := range want {
			if int16(gotU8[i]) != w {
				t.Fatalf("WindowU8Into interp=%v col %d: got %d want %d", interp, i, gotU8[i], w)
			}
		}
	}
	if empty := WindowU8Into(dirtyU8, sig, 0, 100, 0, false, 64, 0.5); len(empty) != 0 {
		t.Fatalf("WindowU8Into empty valid: len=%d", len(empty))
	}

	wantEnv := ResampleEnv(sig[:500], 800, 800)
	gotEnvI16 := ResampleEnvInto(dirtyI16, sig[:500], 800, 800)
	if !reflect.DeepEqual(gotEnvI16, wantEnv) {
		t.Fatal("ResampleEnvInto mismatch with dirty dst")
	}
	gotEnvU8 := ResampleEnvU8Into(dirtyU8, sig[:500], 800, 800)
	for i, w := range wantEnv {
		if int16(gotEnvU8[i]) != w {
			t.Fatalf("ResampleEnvU8Into col %d: got %d want %d", i, gotEnvU8[i], w)
		}
	}

	srcQ := []uint16{0, 1000, 32768, 65000, 65535}
	for _, cpl := range []int{CouplingDC, CouplingAC, CouplingGND} {
		wantQ := CoupleQ8(srcQ, cpl)
		inPlace := append([]uint16(nil), srcQ...)
		gotQ := CoupleQ8Into(inPlace, inPlace, cpl)
		if !reflect.DeepEqual(gotQ, wantQ) {
			t.Fatalf("CoupleQ8Into in-place cpl=%d: got %v want %v", cpl, gotQ, wantQ)
		}
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkWindowNearest(b *testing.B) {
	sig := make([]uint8, 5000)
	for i := range sig {
		sig[i] = uint8(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = Window(sig, 5000, 5000, 2500, false, 800, 0.5)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkWindowInterp(b *testing.B) {
	sig := make([]uint8, 5000)
	for i := range sig {
		sig[i] = uint8(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = Window(sig, 5000, 1000, 2500.37, true, 800, 0.5)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkWindowRailExtend(b *testing.B) {
	sig := make([]uint8, 2048)
	for i := range sig {
		sig[i] = uint8(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = Window(sig, 2048, 2048, 500.25, true, 800, 0.5)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkResampleEnv(b *testing.B) {
	v := make([]uint8, 1000)
	for i := range v {
		v[i] = uint8(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = ResampleEnv(v, 1000, 800)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkRawInt16(b *testing.B) {
	src := make([]uint8, 20480)
	for i := range src {
		src[i] = uint8(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = RawInt16(src)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkCoupleQ8AC(b *testing.B) {
	src := make([]uint16, 20480)
	for i := range src {
		src[i] = uint16(30000 + (i*17)%5000)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = CoupleQ8(src, CouplingAC)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkCoupleQ8DC(b *testing.B) {
	src := make([]uint16, 20480)
	b.ReportAllocs()
	for b.Loop() {
		_ = CoupleQ8(src, CouplingDC)
	}
}

// TRLC-LINKS: REQ-DSO-163
func BenchmarkCoupleQ8GND(b *testing.B) {
	src := make([]uint16, 20480)
	b.ReportAllocs()
	for b.Loop() {
		_ = CoupleQ8(src, CouplingGND)
	}
}

// TRLC-LINKS: REQ-DSO-071
func BenchmarkHeldRanges(b *testing.B) {
	held := make([]bool, 20480)
	for i := 500; i < 600; i++ {
		held[i] = true
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = HeldRanges(held, 20480)
	}
}
