// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"hash/crc32"
	"image"
	"math/rand"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The long run: go test ./render -run NoStalePixel -strip-steps 100000 -strip-seed 7.
var (
	stripSteps = flag.Int("strip-steps", 400, "pictures of each random sequence of TestNoStalePixel")
	stripSeed  = flag.Int64("strip-seed", 1, "the first of its seeds")
	stripSums  = flag.String("strip-sums", "", "write a checksum of each picture drawn from scratch to this file")
)

// walk is an instrument whose state changes at random between pictures.
type walk struct {
	r      *rand.Rand
	scenes []rendertest.Scene
	hud    render.HUD
	f      *sample.Frame
	seq    uint64
	did    []string
}

// TRLC-LINKS: REQ-DSO-021
func (w *walk) scene() {
	s := w.scenes[w.r.Intn(len(w.scenes))]
	skin, face := w.hud.UI.Layout.Skin, w.hud.UI.Layout.Typeface
	w.hud = s.HUD
	w.hud.UI.Layout.Skin, w.hud.UI.Layout.Typeface = skin, face
	w.f = new(sample.Frame)
	w.f.CopyFrom(s.Frame)
	w.record()
	w.did = append(w.did, "scene "+s.Name)
}

// record is the next capture: other codes here and there.
// TRLC-LINKS: REQ-DSO-021
func (w *walk) record() {
	w.seq++
	w.f.Seq, w.f.ContentID = w.seq, w.seq
	d := uint8(w.r.Intn(12))
	for ch := range w.f.Traces {
		c := w.f.Codes8(ch)
		for i := range c {
			if c[i] > 20 && c[i] < 236 {
				c[i] += d
				c[i] -= 5
			}
		}
	}
}

// clone is v with its pointers and slices of structs and texts its own.
// TRLC-LINKS: REQ-DSO-021
func clone(v reflect.Value) {
	switch v.Kind() { //nolint:exhaustive // the default is the rest
	case reflect.Pointer:
		if !v.IsNil() && v.Elem().Kind() == reflect.Struct {
			n := reflect.New(v.Type().Elem())
			n.Elem().Set(v.Elem())
			clone(n.Elem())
			v.Set(n)
		}
	case reflect.Struct:
		for _, f := range v.Fields() {
			if f.CanSet() {
				clone(f)
			}
		}
	case reflect.Array, reflect.Slice:
		if k := v.Type().Elem().Kind(); k != reflect.Struct && k != reflect.String && k != reflect.Array {
			return
		}
		if v.Kind() == reflect.Slice && !v.IsNil() {
			n := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			reflect.Copy(n, v)
			v.Set(n)
		}
		for i := range v.Len() {
			clone(v.Index(i))
		}
	default: // a number, a switch: copied with what holds it
	}
}

// leaves are the texts and switches under v.
// TRLC-LINKS: REQ-DSO-021
func leaves(v reflect.Value, out []reflect.Value) []reflect.Value {
	switch v.Kind() { //nolint:exhaustive // the default is the rest
	case reflect.Pointer:
		if !v.IsNil() {
			out = leaves(v.Elem(), out)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[wsview.Layout]() {
			return out
		}
		for _, f := range v.Fields() {
			if f.CanSet() {
				out = leaves(f, out)
			}
		}
	case reflect.Array, reflect.Slice:
		for i := range v.Len() {
			out = leaves(v.Index(i), out)
		}
	case reflect.String, reflect.Bool:
		out = append(out, v)
	default: // numbers have ranges: the events set them
	}
	return out
}

// anything changes one text or switch of the view, whichever: what a strip
// depends on is not this test's to know either.
// TRLC-LINKS: REQ-DSO-021
func (w *walk) anything() {
	clone(reflect.ValueOf(&w.hud.UI).Elem())
	l := leaves(reflect.ValueOf(&w.hud.UI).Elem(), nil)
	v := l[w.r.Intn(len(l))]
	if v.Kind() == reflect.Bool {
		v.SetBool(!v.Bool())
		return
	}
	s := v.String()
	switch i := strings.IndexAny(s, "0123456789"); {
	case i >= 0:
		s = s[:i] + pick(w.r, "0", "1", "7", "10", "888") + s[i+1:]
	case s == "":
		s = pick(w.r, "x", "12.5 V", "A longer text")
	default:
		s = pick(w.r, s+"i", s+" W", "")
	}
	v.SetString(s)
}

// TRLC-LINKS: REQ-DSO-021
func pick[T any](r *rand.Rand, of ...T) T { return of[r.Intn(len(of))] }

// events are the things that happen to an instrument.
// TRLC-LINKS: REQ-DSO-021
func events() []struct {
	name string
	do   func(w *walk)
} {
	return []struct {
		name string
		do   func(w *walk)
	}{
		{"nothing", func(*walk) {}},
		{"nothing", func(*walk) {}},
		{"record", (*walk).record},
		{"record", (*walk).record},
		{"record", (*walk).record},
		{"scene", (*walk).scene},
		{"scene", (*walk).scene},
		{"skin", func(w *walk) { w.hud.UI.Layout.Skin = w.r.Intn(len(design.Skins)) }},
		{"typeface", func(w *walk) { w.hud.UI.Layout.Typeface = w.r.Intn(len(design.Typefaces)) }},
		{"notice", func(w *walk) {
			w.hud.Notice = pick(w.r, "", "", "Saved", "Saved to USB: SDS00012.PNG (the full instrument screen)", "A note as long as notes get, so that it takes a second line under a sheet and more than one in the box over the traces of a small screen")
		}},
		{"rail note", func(w *walk) {
			w.hud.UI.RailNote = pick(w.r, nil, &wsview.Note{Head: "F1 SCOPE", Text: "again: X-Y"})
		}},
		{"remote", func(w *walk) { w.hud.Remote = pick(w.r, "", "", "Remote: CH1 2 V/div") }},
		{"progress", func(w *walk) { w.hud.UI.HasProgress, w.hud.UI.Progress = w.r.Intn(2) == 0, w.r.Float64() }},
		{"busy", func(w *walk) {
			w.hud.Busy, w.hud.BusyPct, w.hud.BusyPhase = pick(w.r, "", "read"), pick(w.r, -1, 3, 42, 100.0), w.r.Intn(9)
		}},
		{"address", func(w *walk) { w.hud.URL = pick(w.r, "", "http://10.0.0.7:8080", "http://192.0.2.123:8080") }},
		{"volts", func(w *walk) {
			c := &w.hud.Ch[w.r.Intn(2)]
			c.VdivV, c.OffV, c.Probe = pick(w.r, 0.002, 0.05, 0.1, 1, 10), pick(w.r, 0, -2, 0.125, 3.75, -11), pick(w.r, 1, 10, 100.0)
		}},
		{"channel", func(w *walk) {
			c := &w.hud.Ch[w.r.Intn(2)]
			c.Show, c.Inv, c.Cpl = !c.Show, w.r.Intn(4) == 0, w.r.Intn(3)
		}},
		{"level", func(w *walk) {
			w.hud.TrigLvlDiv = pick(w.r, 0, 1.5, -3.98, 5.5)
			w.hud.TrigLvlV, w.hud.TrigSrc, w.hud.TrigRising = w.hud.TrigLvlDiv, w.r.Intn(2), w.r.Intn(2) == 0
		}},
		{"timebase", func(w *walk) {
			w.hud.TdivS = pick(w.r, 1e-8, 500e-6, 200e-6, 0.1)
			if w.r.Intn(2) == 0 { // the capture came
				w.f.Snapshot.TdivS = w.hud.TdivS
			}
		}},
		{"run state", func(w *walk) {
			b := w.r.Intn(64)
			w.hud.Running, w.hud.Norm, w.hud.Single = b&1 != 0, b&2 != 0, b&4 != 0
			w.hud.Trigd, w.hud.Waiting, w.hud.UI.Stale = b&8 != 0, b&16 != 0, b&32 != 0
			w.hud.WaitS, w.hud.AutosetBusy = float64(b), w.r.Intn(8) == 0
		}},
		{"cursors", func(w *walk) {
			w.hud.CurOn, w.hud.CurType, w.hud.CurSel = w.r.Intn(4) != 0, w.r.Intn(2), w.r.Intn(2)
			w.hud.CurX, w.hud.CurY = [2]float64{w.r.Float64(), w.r.Float64()}, [2]float64{w.r.Float64(), w.r.Float64()}
		}},
		{"zoom", func(w *walk) {
			w.hud.Zoom, w.hud.ZoomOff = pick(w.r, 1, 2, 10, 100), w.r.Float64()-0.5
			w.hud.TrigPosFrac = pick(w.r, 0, 0.5, 0.5, 0.93, 1)
		}},
		{"focus", func(w *walk) { w.hud.UI.Layout.Focus = w.r.Intn(3) == 0 }},
		{"readouts", func(w *walk) {
			w.hud.Counter, w.hud.ViewPending = pick(w.r, "", "1.000 kHz", "12.345678 MHz"), w.r.Intn(3) == 0
			w.hud.UI.TrigFreq, w.hud.UI.TrigCh = pick(w.r, "", "9.99 Hz", "100.001 kHz"), w.r.Intn(2)
			w.hud.RateNote, w.hud.Roll = pick(w.r, "", "", "bus trigger"), w.r.Intn(4) == 0
		}},
		{"stream", func(w *walk) { w.hud.StreamOn, w.hud.StreamList = w.r.Intn(3) == 0, w.r.Intn(3) == 0 }},
		{"menu", func(w *walk) {
			w.hud.UI.Keys = nil
			if w.r.Intn(2) == 0 {
				w.hud.UI.Keys = &wsview.Keys{Title: "TRIG", Items: [5]wsview.Key{{Label: "Type", Value: pick(w.r, "Edge", "Pulse")}, {Label: "Slope", Sel: true}, {}, {Label: "Back", Dim: true}}}
			}
		}},
		{"anything", (*walk).anything},
		{"anything", (*walk).anything},
		{"anything", (*walk).anything},
	}
}

// differ is the rectangle two pages differ in.
// TRLC-LINKS: REQ-DSO-021
func differ(a, b []byte, w int) (r image.Rectangle) {
	for i := 0; i < len(a); i += 2 {
		if a[i] != b[i] || a[i+1] != b[i+1] {
			x, y := i/2%w, i/2/w
			r = r.Union(image.Rect(x, y, x+1, y+1))
		}
	}
	return r
}

// A page drawn on again and again, with whatever lies on it between two
// pictures, is byte for byte the page drawn from scratch: over random
// sequences of all that changes on an instrument.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168, REQ-DSO-211, REQ-DSO-322, REQ-DSO-324
func TestNoStalePixel(t *testing.T) {
	sums := bufio.NewWriter(new(bytes.Buffer))
	if *stripSums != "" {
		out, err := os.Create(*stripSums)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = out.Close() }()
		sums = bufio.NewWriter(out)
	}
	copied, drawn := render.NoStripWays, render.NoStripWays
	for i, m := range []*render.Metrics{&render.Metrics800x480, &render.Metrics800x480, &render.Metrics1024x600} {
		w := &walk{r: rand.New(rand.NewSource(*stripSeed + int64(i))), scenes: rendertest.ShellScenes(), seq: 1 << 40}
		render.ResetShellHold()
		page, fresh := render.NewImage565(m), render.NewImage565(m)
		w.scene()
		evs := events()
		for step := range *stripSteps {
			w.did = w.did[:0]
			for range w.r.Intn(3) {
				e := evs[w.r.Intn(len(evs))]
				w.did = append(w.did, e.name)
				e.do(w)
			}
			f := w.f
			if w.r.Intn(50) == 0 {
				f = nil
			}
			if w.r.Intn(4) == 0 { // the saver, another picture: the page holds anything
				_, _ = w.r.Read(page.Pix)
			}
			due := w.r.Intn(4) == 0
			was := render.KeepShellState()
			render.RestoreShellState(&was, due)
			render.Render(page, f, w.hud, true)
			render.StripWays(page, &copied, &drawn)
			render.ForgetPage(fresh)
			render.RestoreShellState(&was, due)
			render.Render(fresh, f, w.hud, true)
			if w.r.Intn(10) == 0 {
				busy := render.HUD{Busy: "read", BusyPct: float64(w.r.Intn(120) - 10), BusyPhase: step, URL: w.hud.URL}
				render.RedrawStatusSlot(page, busy)
				render.RedrawStatusSlot(fresh, busy)
			}
			if !bytes.Equal(page.Pix, fresh.Pix) {
				t.Fatalf("screen %d, seed %d, picture %d after %v: the page differs from one drawn from scratch in %v", m.W, *stripSeed+int64(i), step, w.did, differ(page.Pix, fresh.Pix, m.W))
			}
			_, _ = fmt.Fprintf(sums, "%d %d %08x %v\n", i, step, crc32.ChecksumIEEE(fresh.Pix), w.did)
		}
	}
	if err := sums.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Logf("strips %v: copied %v, drawn %v", render.StripNames, copied, drawn)
	for k, name := range render.StripNames {
		if copied[k] == 0 || drawn[k] == 0 {
			t.Errorf("the %s was copied %d times and drawn %d times: the sequences test nothing of it", name, copied[k], drawn[k])
		}
	}
}

// TestNoStalePixel's comparison sees a single stale pixel of any strip.
// TRLC-LINKS: REQ-DSO-021
func TestAStalePixelShows(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range rendertest.ShellScenes() {
		for k, name := range render.StripNames {
			page := render.NewImage565(&render.Metrics800x480)
			for range 4 {
				render.Render(page, s.Frame, s.HUD, true)
			}
			good := slices.Clone(page.Pix)
			if !render.SpoilStrip(page, k) {
				continue
			}
			render.Render(page, s.Frame, s.HUD, true)
			if bytes.Equal(good, page.Pix) {
				if name != "sheet" { // its middle may be under the live preview
					t.Errorf("%s: a stale pixel of the %s is not on the page", s.Name, name)
				}
				continue
			}
			seen[name] = true
		}
	}
	for _, name := range render.StripNames {
		if !seen[name] {
			t.Errorf("no scene keeps the %s", name)
		}
	}
}

// Every scene's strips are ones a tape can stand for, in every typeface: one
// that is not would be drawn twice.
// TRLC-LINKS: REQ-DSO-021
func TestStripsAreTaped(t *testing.T) {
	for _, s := range rendertest.ShellScenes() {
		for face := range design.Typefaces {
			s.HUD.UI.Layout.Typeface = face
			page := render.NewImage565(&render.Metrics800x480)
			for range 3 {
				render.Render(page, s.Frame, s.HUD, true)
			}
			if rest := render.StripsAtRest(page); len(rest) > 0 {
				t.Errorf("%s in %s: %v not taped", s.Name, design.Typefaces[face].Name, rest)
			}
		}
	}
}
