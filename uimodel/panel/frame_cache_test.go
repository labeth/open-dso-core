// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// mutations walks v and calls try with each value under it changed, one at a
// time, and put back after.
// TRLC-LINKS: REQ-DSO-211
func mutations(t *testing.T, v reflect.Value, path string, try func(path string)) {
	t.Helper()
	switch v.Kind() { //nolint:exhaustive // default: a kind no view holds fails the test
	case reflect.Struct:
		for i := range v.NumField() {
			mutations(t, v.Field(i), path+"."+v.Type().Field(i).Name, try)
		}
	case reflect.Array:
		for i := range v.Len() {
			mutations(t, v.Index(i), fmt.Sprintf("%s[%d]", path, i), try)
		}
	case reflect.Slice:
		old := reflect.ValueOf(v.Interface())
		one := reflect.MakeSlice(v.Type(), 1, 1)
		v.Set(one)
		try(path + " one longer than none")
		mutations(t, v.Index(0), path+"[0]", try)
		v.Set(old)
	case reflect.Pointer:
		old := reflect.ValueOf(v.Interface())
		v.Set(reflect.New(v.Type().Elem()))
		try(path + " present")
		mutations(t, v.Elem(), path, try)
		v.Set(old)
	case reflect.Interface: // a row's value: a number, a choice, a text, a switch
		for _, x := range []any{1.5, 1, "1", true, false} {
			v.Set(reflect.ValueOf(x))
			try(fmt.Sprintf("%s as the %T %v", path, x, x))
		}
		v.SetZero()
	case reflect.String:
		old := v.String()
		v.SetString(old + "x")
		try(path)
		v.SetString(old)
	case reflect.Bool:
		v.SetBool(!v.Bool())
		try(path)
		v.SetBool(!v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(v.Int() + 1)
		try(path)
		v.SetInt(v.Int() - 1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(v.Uint() + 1)
		try(path)
		v.SetUint(v.Uint() - 1)
	case reflect.Float64, reflect.Float32:
		old := v.Float()
		v.SetFloat(old + 0.5)
		try(path)
		v.SetFloat(old)
	default:
		t.Fatalf("%s: a %s the test does not know how to change", path, v.Kind())
	}
}

// Every field of the panel snapshot, nested ones and list elements too,
// changes its fingerprint: a remote waiting for a change is told of any.
// TRLC-LINKS: REQ-DSO-211
func TestStatusSigEveryField(t *testing.T) {
	var st Status
	sum := func() uint64 {
		h := newSig()
		h.status(&st)
		return uint64(h)
	}
	n := 0
	seen := map[uint64]string{sum(): "the zero snapshot"}
	mutations(t, reflect.ValueOf(&st).Elem(), "Status", func(path string) {
		n++
		s := sum()
		if was, dup := seen[s]; dup {
			t.Errorf("%s: the fingerprint is that of %s", path, was)
		}
		seen[s] = path
	})
	if n < 100 {
		t.Fatalf("only %d fields changed", n)
	}
}

// The texts made without fmt read as fmt made them, twice over and from the
// table, and the decade and half-unit tables as the arithmetic.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func TestFrameTextsReadAsFmt(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	eq := func(got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	for i := range 40000 {
		v := (rng.Float64()*2 - 1) * math.Pow(10, float64(rng.Intn(14)-7))
		n := rng.Intn(400) - 100
		if i%50 == 0 {
			v = []float64{0, math.Copysign(0, -1), math.NaN(), math.Inf(1), math.Inf(-1), 0.5, 1.5, 9.995, 1e300}[i/50%9]
		}
		for dec := range 4 {
			want := fmt.Sprintf("%.*f", dec, v)
			if strings.Trim(want, "-0.") == "" { // a zero has no sign
				want = strings.TrimPrefix(want, "-")
			}
			eq(fixed(v, dec), want)
		}
		eq(itoa(n), strconv.Itoa(n))
		eq(itoa2(n), fmt.Sprintf("%02d", n))
		a, b := strings.Repeat("µ", rng.Intn(90)), fmt.Sprint(v)
		eq(join(a, "", b), a+b)
		eq(join1([]string{a, b, "x"}), strings.Join([]string{a, b, "x"}, " "))
	}
	eq(join1(nil), "")
	for d := -12; d <= 12; d++ {
		p := math.Pow(10, float64(d))
		for _, k := range []float64{1, 1 - 1e-9, 1 + 1e-9, 1 - 1e-16, 1 + 2.3e-16, 1.7, 5, 9.99, 9.9999999, 9.9999999999} {
			if got, want := floorLog10(p*k), int(math.Floor(math.Log10(p*k))); got != want {
				t.Fatalf("floorLog10(%g) = %d, want %d", p*k, got, want)
			}
		}
	}
	for sig := range 12 {
		if halfUnit(sig) != 0.5*math.Pow(10, float64(-sig)) {
			t.Fatalf("halfUnit(%d)", sig)
		}
	}
}

// Each input of a pane's analysis, changed alone, changes the key its
// results are kept under; nothing changed, the key stands.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-217, REQ-DSO-218
func TestAnalysisKeysMoveWithEveryInput(t *testing.T) {
	c, _ := stateC(t)
	f := sample.Frame{}
	f.SampleS = 1e-6
	type in struct {
		name string
		set  func(s *sv, f *sample.Frame)
	}
	vert := []in{
		{"V/div", func(s *sv, _ *sample.Frame) { s.vert[0].vdiv *= 2 }},
		{"range", func(s *sv, _ *sample.Frame) { s.vert[0].rng *= 2 }},
		{"offset", func(s *sv, _ *sample.Frame) { s.offV[0] += 0.1 }},
		{"probe", func(s *sv, _ *sample.Frame) { s.probe[0] = 10 }},
		{"timebase", func(s *sv, _ *sample.Frame) { s.st.TdivS *= 2 }},
	}
	all := slices.Concat(vert, []in{
		{"magnification", func(s *sv, _ *sample.Frame) { s.vert[0].zoom += 2 }},
		{"coupling", func(s *sv, _ *sample.Frame) { s.cpl[0] = dsp.CoupleAC }},
		{"invert", func(s *sv, _ *sample.Frame) { s.inv[0] = !s.inv[0] }},
		{"acquisition", func(s *sv, _ *sample.Frame) { s.st.AcqMode++ }},
	})
	bus := []in{
		{"protocol", func(s *sv, _ *sample.Frame) { s.decProto++ }},
		{"baud", func(s *sv, _ *sample.Frame) { s.decBaud++ }},
		{"channel A", func(s *sv, _ *sample.Frame) { s.decChA++ }},
		{"channel B", func(s *sv, _ *sample.Frame) { s.decChB++ }},
		{"CPOL", func(s *sv, _ *sample.Frame) { s.decCPOL = !s.decCPOL }},
		{"CPHA", func(s *sv, _ *sample.Frame) { s.decCPHA = !s.decCPHA }},
	}
	for _, k := range []struct {
		name string
		key  func(s *sv, f *sample.Frame) any
		ins  []in
	}{
		{"statistics", func(s *sv, _ *sample.Frame) any { return statKey(s) }, slices.Concat(all, []in{
			{"trigger source", func(s *sv, _ *sample.Frame) { s.st.TrigSource++ }},
			{"trigger type", func(s *sv, _ *sample.Frame) { s.st.TrigType++ }},
			{"slope", func(s *sv, _ *sample.Frame) { s.st.TrigRising = !s.st.TrigRising }},
			{"level", func(s *sv, _ *sample.Frame) { s.trigSaved = instrument.TrigLevelSaved{Word: s.trigSaved.Word + 1} }},
			{"averages", func(s *sv, _ *sample.Frame) { s.st.AvgCount++ }},
			{"high resolution", func(s *sv, _ *sample.Frame) { s.st.EresLen++ }},
			{"bandwidth limit", func(s *sv, _ *sample.Frame) { s.bwl[0] = !s.bwl[0] }},
			{"any other setting a reading depends on", func(s *sv, _ *sample.Frame) { s.st.ScaleGen++ }},
		})},
		{"eye", func(s *sv, f *sample.Frame) any { return eyeKeyOf(s, f, s.decChA, float64(s.decBaud)) }, slices.Concat(all, []in{
			{"sample interval", func(_ *sv, f *sample.Frame) { f.SampleS *= 2 }},
			{"zoom", func(s *sv, _ *sample.Frame) { s.zoom++ }},
			{"zoom position", func(s *sv, _ *sample.Frame) { s.zoomOff += 0.1 }},
			{"trigger position", func(s *sv, _ *sample.Frame) { s.st.TrigPosFrac += 0.1 }},
			bus[0], bus[1], bus[2],
		})},
		{"packet list", func(s *sv, _ *sample.Frame) any { return busListKey(s) }, slices.Concat(bus, vert[4:], []in{
			{"bit order", func(s *sv, _ *sample.Frame) { s.decLSB = !s.decLSB }},
			{"data delay", func(s *sv, _ *sample.Frame) { s.decDelayAuto, s.decDelayNs = false, s.decDelayNs+1.5 }},
			{"delay measured", func(s *sv, _ *sample.Frame) { s.decDelayAuto = !s.decDelayAuto }},
			{"layer", func(s *sv, _ *sample.Frame) { s.decLayer += "x" }},
			{"layer address", func(s *sv, _ *sample.Frame) { s.decLayerAddr++ }},
			{"layer direction", func(s *sv, _ *sample.Frame) { s.decLayerDir++ }},
			{"parity", func(s *sv, _ *sample.Frame) { s.decParity += "x" }},
			{"polarity", func(s *sv, _ *sample.Frame) { s.decInv = !s.decInv }},
			{"data rate", func(s *sv, _ *sample.Frame) { s.decDataBaud += 1e6 }},
		})},
		{"bus features", func(s *sv, _ *sample.Frame) any { return busFeatureKey(s) }, bus},
		{"repeat test", func(s *sv, _ *sample.Frame) any { return stabKey(s) }, slices.Concat(vert[:1], vert[2:])},
	} {
		was := map[any]string{k.key(c.snap(), &f): "nothing"}
		if _, same := was[k.key(c.snap(), &f)]; !same {
			t.Errorf("%s: the key moved with nothing changed", k.name)
		}
		for _, in := range k.ins {
			s, g := c.snap(), f
			in.set(s, &g)
			key := k.key(s, &g)
			if w, dup := was[key]; dup {
				t.Errorf("%s: a change of %s keeps the key of %s", k.name, in.name, w)
			}
			was[key] = in.name
		}
	}
}

// The readouts' names follow the list and the scope's channels.
// TRLC-LINKS: REQ-DSO-217
func TestMeasLabelsFollowTheReadouts(t *testing.T) {
	c, _ := stateC(t)
	s := c.snap()
	for _, l := range [][]measItem{{{0, 0}}, {{1, 0}}, {{1, 1}}, {{0, 0}, {1, 1}}, {{1, 1}, {0, 0}}, nil, {{0, 0}}} {
		s.meas = l
		for range 2 {
			got := c.measLabelsOf(s)
			var want []string
			for _, it := range l {
				want = append(want, measItemLabels[s.chOf(it.ch)][it.param])
			}
			if !slices.Equal(got, want) {
				t.Fatalf("%v: %q, want %q", l, got, want)
			}
		}
	}
}

// screenExtremesRef is the column extremes of a coupled copy of the record,
// as they were taken before the shift was applied to the extremes.
// TRLC-LINKS: REQ-DSO-218
func screenExtremesRef(f *sample.Frame, s *sv, ch, cols int) (lows, highs []float64) {
	g := *f
	r := *s
	sig := dsp.CoupleDisplay(framecalc.Channel(f, ch, framecalc.Valid(f)), s.cpl[ch])
	r.cpl[ch] = dsp.CoupleDC
	lows, highs = make([]float64, cols), make([]float64, cols)
	copy(framecalc.Channel(&g, ch, framecalc.Valid(&g)), sig)
	screenExtremes(&g, &r, ch, lows, highs)
	return lows, highs
}

// The repeat test's columns under AC and GND are those of the coupled
// record, clamping at the converter's ends included.
// TRLC-LINKS: REQ-DSO-096, REQ-DSO-218
func TestScreenExtremesCoupled(t *testing.T) {
	c, _ := stateC(t)
	rng := rand.New(rand.NewSource(1))
	for it := range 40 {
		f := toneFrame("")
		sig := framecalc.Channel(f, 0, framecalc.Valid(f))
		base := rng.Intn(256)
		for i := range sig {
			sig[i] = uint8(min(max(base+rng.Intn(80)-40, 0), 255))
		}
		if it%4 == 0 {
			copy(sig[len(sig)/2:], slices.Repeat([]uint8{255}, len(sig)/3))
		}
		s := c.snap()
		s.cpl[0] = it % 3
		orig := slices.Clone(sig)
		lows, highs := make([]float64, stabCols), make([]float64, stabCols)
		if !screenExtremes(f, s, 0, lows, highs) {
			t.Fatal("no extremes")
		}
		if !slices.Equal(sig, orig) {
			t.Fatal("the record was changed")
		}
		wl, wh := screenExtremesRef(f, s, 0, stabCols)
		if !slices.Equal(lows, wl) || !slices.Equal(highs, wh) {
			t.Fatalf("coupling %d: extremes differ", s.cpl[0])
		}
	}
}

// The frame's state is lent from a pool, the texts and lists are shared: what
// a tick handed out must read the same after any number of later ones.
// TRLC-LINKS: REQ-DSO-211
func TestHUDKeepsItsValues(t *testing.T) {
	synctest.Test(t, testHUDKeepsItsValues)
}

// testHUDKeepsItsValues is TestHUDKeepsItsValues in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-211
func testHUDKeepsItsValues(t *testing.T) {
	r := newViewRig(t)
	acts := fuzzAlphabet()
	slices.SortFunc(acts, func(a, b fuzzAction) int { return strings.Compare(a.name, b.name) })
	rng := rand.New(rand.NewSource(11))
	text := func(v any) string { return string(dumpValue(nil, reflect.ValueOf(v))) }
	type kept struct {
		hud, st   any
		hudT, stT string
	}
	var ring [4]kept
	r.show(uartFrame([]string{"Hello\r\n"}, 460800, 80e-6, 100e-9, 8000))
	for i := range 800 {
		acts[rng.Intn(len(acts))].run(r)
		r.clk.advance(100e6)
		r.c.OnFrame(r.f)
		k := &ring[i%len(ring)]
		if k.hud != nil && (text(k.hud) != k.hudT || text(k.st) != k.stT) {
			t.Fatalf("step %d: a view handed out %d ticks ago has changed", i, len(ring))
		}
		hud, st := r.c.HUD(2), r.c.PanelStatus()
		*k = kept{&hud, &st, text(&hud), text(&st)}
	}
	r.c.srCancel("cancelled")
}

// dumpValue appends every value under v, without the pointers' addresses.
// TRLC-LINKS: REQ-DSO-211
func dumpValue(b []byte, v reflect.Value) []byte {
	switch v.Kind() { //nolint:exhaustive // the plain kinds are printed below
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() || strings.HasSuffix(v.Type().String(), "Spectrogram") {
			return append(b, "nil "...)
		}
		return dumpValue(b, v.Elem())
	case reflect.Struct:
		for _, field := range v.Fields() {
			b = dumpValue(b, field)
		}
		return b
	case reflect.Slice, reflect.Array:
		b = fmt.Appendf(b, "#%d ", v.Len())
		if e := v.Type().Elem().Kind(); e >= reflect.Bool && e <= reflect.Float64 {
			return fmt.Appendf(b, "%v ", v)
		}
		for i := range v.Len() {
			b = dumpValue(b, v.Index(i))
		}
		return b
	case reflect.Func, reflect.Chan, reflect.Map:
		return b
	}
	return fmt.Appendf(b, "%v ", v)
}

// The display loop, the web's screen grab and the keys at once (for -race).
// TRLC-LINKS: REQ-DSO-211
func TestHUDFromSeveralGoroutines(t *testing.T) {
	c, _ := stateC(t)
	frames := []*sample.Frame{toneFrame(""), uartFrame([]string{"Hi"}, 9600, 1e-3, 1e-6, 20000)}
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			f := *frames[g%2]
			for i := range 60 {
				switch g {
				case 3:
					tapKey(c, []string{KeyF1, KeyF2, KeyF3, KeyF4, KeyF5, KeyMenu}[i%6])
				default:
					f.Seq, f.ContentID = uint64(1000*g+i+1), uint64(1000*g+i+1)
					c.OnFrame(&f)
					hud := c.HUD(2)
					st := c.PanelStatus()
					if st.Workspace == "" || hud.UI.Scope == nil && hud.UI.Bus == nil && hud.UI.Eye == nil && hud.UI.Visual == nil && hud.UI.Spec == nil && hud.UI.Meas == nil && hud.UI.Cmp == nil && hud.UI.Sheet == nil {
						t.Error("an empty view")
					}
				}
			}
		})
	}
	wg.Wait()
}

// The steady Scope tick of the panel model: the analysis of a new record
// makes nothing, the HUD its pane and its tool line.
// TRLC-LINKS: REQ-DSO-168
func TestScopeFrameAllocations(t *testing.T) {
	for _, st := range frameStates()[:2] {
		c, fe := stateC(t)
		eng, ok := c.eng.(*fakeEng)
		if !ok {
			t.Fatal("the panel's engine is not the fake one")
		}
		st.set(c, eng, fe)
		f := *st.frame
		f.Seq, f.ContentID = 1, 1
		tick := func() { f.Seq++; f.ContentID++; c.OnFrame(&f) }
		for range 20 {
			tick()
			c.HUD(2)
		}
		if n := testing.AllocsPerRun(100, tick); n > 0 {
			t.Errorf("%s: a new record allocates %.0f times", st.name, n)
		}
		if n := testing.AllocsPerRun(100, func() { c.HUD(2) }); n > 2 {
			t.Errorf("%s: the HUD allocates %.0f times, want 2", st.name, n)
		}
	}
}
