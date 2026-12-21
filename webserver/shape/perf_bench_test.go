// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package shape

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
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
		c := int64(x) * int64(envCols) / int64(n) // int64: the product outgrows a 32-bit int
		if c < int64(len(v)) {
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
		if !slices.Equal(got, want) {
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
	}

	wantEnv := ResampleEnv(sig[:500], 800, 800)
	gotEnvI16 := ResampleEnvInto(dirtyI16, sig[:500], 800, 800)
	if !reflect.DeepEqual(gotEnvI16, wantEnv) {
		t.Fatal("ResampleEnvInto mismatch with dirty dst")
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

// TestWindowParityRandom compares Window with the reference over random
// records, windows, anchors (whole, half and arbitrary sample positions, off
// both ends) and column counts.
// TRLC-LINKS: REQ-DSO-163
func TestWindowParityRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	sig := make([]uint8, 5000)
	for i := range sig {
		sig[i] = uint8(rng.UintN(256))
	}
	cols := []int{1, 2, 3, 64, 100, 333, 777, 800, 1024, 2048, 4096}
	for i := range 20000 {
		valid := 1 + rng.IntN(len(sig))
		win := rng.IntN(valid + 200)
		n := cols[rng.IntN(len(cols))]
		edge := rng.Float64()*float64(valid)*1.4 - 0.2*float64(valid)
		if i%3 == 0 {
			edge = math.Round(edge*2) / 2
		}
		posFrac := []float64{0, 0.1, 0.5, 0.3, 1}[rng.IntN(5)]
		interp := i%2 == 0
		want := refWindow(sig, valid, win, edge, interp, n, posFrac)
		if got := Window(sig, valid, win, edge, interp, n, posFrac); !slices.Equal(got, want) {
			t.Fatalf("valid %d win %d edge %v interp %v n %d posFrac %v differs", valid, win, edge, interp, n, posFrac)
		}
	}
}

// Every pair of codes at fractions on and beside the rounding halves.
// TRLC-LINKS: REQ-DSO-163
func TestWindowRounding(t *testing.T) {
	for a := range 256 {
		for _, b := range []int{0, 1, a, a ^ 1, 255 - a, 255} {
			sig := []uint8{uint8(a), uint8(b), 0}
			for _, at := range []float64{0.5, math.Nextafter(0.5, 0), math.Nextafter(0.5, 1), 0.25, 1.0 / 3, 0.1, 1e-17} {
				// one column, at the anchor
				want := refWindow(sig, 3, 3, at, true, 1, 0)
				if got := Window(sig, 3, 3, at, true, 1, 0); got[0] != want[0] {
					t.Fatalf("codes %d, %d at %v: %d, want %d", a, b, at, got[0], want[0])
				}
			}
		}
	}
}

// Column steps whose x*envCols is past a 32-bit int.
// TRLC-LINKS: REQ-DSO-163
func TestResampleEnvWide(t *testing.T) {
	v := make([]uint8, 3<<20)
	for i := range v {
		v[i] = uint8(i * 31 >> 3)
	}
	for _, n := range []int{64, 1000, 4095, 4096} {
		if !slices.Equal(ResampleEnv(v, len(v), n), refResampleEnv(v, len(v), n)) {
			t.Fatalf("n %d differs", n)
		}
	}
}

// TestCoupleQ8ParityRandom compares random records' AC coupling with the
// reference, their means whole, half and arbitrary, at both rails.
// TRLC-LINKS: REQ-DSO-163
func TestCoupleQ8ParityRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for range 5000 {
		src := make([]uint16, 1+rng.IntN(64))
		base, span := rng.IntN(65536), 1+rng.IntN(65536)
		for i := range src {
			src[i] = uint16(min(base+rng.IntN(span), 65535))
		}
		if !slices.Equal(CoupleQ8(src, CouplingAC), refCoupleQ8(src, CouplingAC)) {
			t.Fatalf("%v differs", src)
		}
	}
}

// The Into forms keep storage that is large enough.
// TRLC-LINKS: REQ-DSO-163
func TestIntoAllocsNothing(t *testing.T) {
	sig, q, held := make([]uint8, 4096), make([]uint16, 4096), make([]bool, 4096)
	held[7], held[9] = true, true
	i16, u16, runs := make([]int16, 4096), make([]uint16, 4096), make([][2]int, 0, 8)
	if n := testing.AllocsPerRun(20, func() {
		i16 = WindowInto(i16, sig, 4096, 4000, 2000.3, true, 2048, 0.5)
		i16 = ResampleEnvInto(i16, sig, 4096, 2048)
		i16 = RawInt16Into(i16, sig)
		for cpl := range 3 {
			u16 = CoupleQ8Into(u16, q, cpl)
		}
		runs = HeldRangesInto(runs, held, len(held))
	}); n != 0 {
		t.Fatalf("%v allocations", n)
	}
	if want := [][2]int{{7, 8}, {9, 10}}; !slices.Equal(runs, want) {
		t.Fatalf("held %v, want %v", runs, want)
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
		benchOut = Window(sig, 5000, 5000, 2500, false, 800, 0.5)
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
		benchOut = Window(sig, 5000, 1000, 2500.37, true, 800, 0.5)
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
		benchOut = Window(sig, 2048, 2048, 500.25, true, 800, 0.5)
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
		benchOut = ResampleEnv(v, 1000, 800)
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
		benchOut = RawInt16(src)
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

// The page's column count, its deep window drawn on it.
// TRLC-LINKS: REQ-DSO-163
func BenchmarkWindowPage(b *testing.B) {
	sig := make([]uint8, 5000)
	for i := range sig {
		sig[i] = uint8(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		benchOut = Window(sig, 5000, 1000, 2500.37, true, 2048, 0.5)
	}
}

// benchOut keeps a result reachable, so its storage is allocated as a
// caller's is.
var benchOut []int16
