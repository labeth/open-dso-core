// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/testenv"
	"github.com/labeth/open-dso-core/webclient"
	"github.com/labeth/open-dso-core/webserver/webtest"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// decoded is one frame as binframe.test.cjs prints it: typed arrays as
// {type, v}, every other field as it is.
type decoded map[string]json.RawMessage

// array is a decoded typed array.
type array struct {
	Type string    `json:"type"`
	V    []float64 `json:"v"`
}

// arr reads field k as a typed array.
// TRLC-LINKS: REQ-DSO-163
func (d decoded) arr(t *testing.T, k string) array {
	t.Helper()
	var a array
	if err := json.Unmarshal(d[k], &a); err != nil {
		t.Fatalf("%s: %v (%s)", k, err, d[k])
	}
	return a
}

// num reads field k as a number.
// TRLC-LINKS: REQ-DSO-163
func (d decoded) num(t *testing.T, k string) float64 {
	t.Helper()
	var v float64
	if err := json.Unmarshal(d[k], &v); err != nil {
		t.Fatalf("%s: %v (%s)", k, err, d[k])
	}
	return v
}

// encode is a sample frame on the wire with the page's shaping fields set.
// TRLC-LINKS: REQ-DSO-163
func encode(t *testing.T, f *sample.Frame) []byte {
	t.Helper()
	var w wire.Frame
	w.FromSample(f)
	w.Header.Cols, w.Header.EdgeX = f.Traces[0].Valid, f.TriggerAt
	b, err := wire.EncodeFrame2(&w)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The Go encoder's frames decode in the page's binframe.js to the frame
// object the page draws: a two-channel 8-bit scope's reply of every shape
// value for value, and four channels of 12-bit left-aligned words to display
// units that keep every code.
// TRLC-LINKS: REQ-DSO-163
func TestFrameNodeRoundTrip(t *testing.T) {
	testenv.NeedNode(t)
	dir := t.TempDir()
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, rep := range replies() {
		var f wire.Frame
		f.FromReply(rep)
		b, err := wire.EncodeFrame2(&f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		write(name+".bin", b)
	}
	wide := webtest.WideRecord(3, 600)
	write("wide.bin", encode(t, wide))

	cmd := exec.CommandContext(t.Context(), "node", "binframe.test.cjs", dir)
	cmd.Dir = webclient.Dir()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	got := map[string]decoded{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var line struct {
			Name  string  `json:"name"`
			Frame decoded `json:"frame"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("%v: %.200s", err, sc.Bytes())
		}
		if line.Frame == nil {
			t.Fatalf("%s did not decode", line.Name)
		}
		got[line.Name] = line.Frame
	}

	for name, rep := range replies() {
		checkReply(t, name, got[name+".bin"], rep)
	}
	w := got["wide.bin"]
	for ch, tr := range wide.Traces {
		n := ch + 1
		c := w.arr(t, "c"+string(rune('0'+n)))
		if c.Type != "Float32Array" || len(c.V) != tr.Valid {
			t.Fatalf("C%d: %s[%d]", n, c.Type, len(c.V))
		}
		for i, word := range tr.Codes16 {
			want := 128 + (float64(word)-0x8000)*25/7680
			if math.Abs(c.V[i]-want) > 1e-4 {
				t.Fatalf("C%d[%d]: %g, want %g", n, i, c.V[i], want)
			}
			// one 12-bit code is 25/480 display units: every code stays apart
			if i > 0 && word != tr.Codes16[i-1] && c.V[i] == c.V[i-1] {
				t.Fatalf("C%d[%d]: two codes drawn alike", n, i)
			}
		}
		if vpc := w.num(t, "vpc"+string(rune('0'+n))); math.Abs(vpc-tr.Scale.PerCode*7680/25) > 1e-15 {
			t.Fatalf("C%d volts per unit %g", n, vpc)
		}
	}
}

// checkReply compares the page's frame object with the reply it was built
// from: every array value for value, the scales, and what the samples are.
// TRLC-LINKS: REQ-DSO-163
func checkReply(t *testing.T, name string, f decoded, rep wire.FrameReply) {
	t.Helper()
	for k, want := range map[string][]int16{
		"c1": rep.C1, "c2": rep.C2, "vc1": rep.VC1, "vc2": rep.VC2,
		"e1min": rep.E1Min, "e1max": rep.E1Max, "e2min": rep.E2Min, "e2max": rep.E2Max,
	} {
		if want == nil {
			if _, has := f[k]; has {
				t.Fatalf("%s carries %s", name, k)
			}
			continue
		}
		a, words := f.arr(t, k), map[string][]uint16{"c1": rep.Q1, "c2": rep.Q2}[k]
		if typ := map[bool]string{false: "Int16Array", true: "Float32Array"}[words != nil]; a.Type != typ || len(a.V) != len(want) {
			t.Fatalf("%s %s: %s[%d], want %s[%d]", name, k, a.Type, len(a.V), typ, len(want))
		}
		for i, v := range want {
			w := float64(v)
			if words != nil {
				w = float64(words[i]) / 256
			}
			if a.V[i] != w {
				t.Fatalf("%s %s[%d]: %g, want %g", name, k, i, a.V[i], w)
			}
		}
	}
	for k, want := range map[string]float64{
		"vpc1": rep.Vpc1, "vpc2": rep.Vpc2, "off1_v": rep.Off1V, "off2_v": rep.Off2V, "seq": float64(rep.Seq),
		"cols": float64(rep.Cols), "edge_x": rep.EdgeX, "edge_frac": rep.EdgeFrac, "win_frac": rep.WinFrac,
	} {
		if v := f.num(t, k); math.Abs(v-want) > 1e-15 {
			t.Fatalf("%s %s: %g, want %g", name, k, v, want)
		}
	}
	for k, want := range map[string]bool{"is_env": rep.IsEnv, "peak_detect": rep.PeakDetect, "ordered": rep.Ordered} {
		if got := string(f[k]) == "true"; got != want {
			t.Fatalf("%s %s: %v, want %v", name, k, got, want)
		}
	}
}

// replies are replies of every shape: native, deep with margins and a view
// window, envelope, precision words and all margin.
// TRLC-LINKS: REQ-DSO-163
func replies() map[string]wire.FrameReply {
	base := wire.FrameReply{Seq: 8, Cols: 6, EdgeX: 3, EdgeFrac: 0.5, WinFrac: 1, Vpc1: 0.04, Vpc2: 0.02, Off1V: 0.1, Off2V: -0.05}
	native := base
	native.C1, native.C2 = []int16{1, 2, 3, 4, 5, 6}, []int16{250, 251, 252, 253, 254, 255}
	deep := base
	deep.Depth = 6
	deep.C1, deep.C2 = []int16{-1, -1, 30, 31, 32, -1}, []int16{-1, -1, 40, 41, 42, -1}
	deep.PeakDetect, deep.Ordered = true, true
	deep.ViewA, deep.ViewB, deep.ViewN = 0.25, 0.75, 3
	deep.VC1, deep.VC2 = []int16{7, 8, 9}, []int16{17, 18, 19}
	env := base
	env.IsEnv, env.PeakDetect, env.Ordered = true, true, true
	env.E1Min, env.E1Max = []int16{1, 2, 3, 4, 5, 6}, []int16{11, 12, 13, 14, 15, 16}
	env.E2Min, env.E2Max = []int16{21, 22, 23, 24, 25, 26}, []int16{31, 32, 33, 34, 35, 36}
	plainEnv := env // an envelope over a record that is not peak pairs
	plainEnv.PeakDetect = false
	prec := native
	prec.FractionBits = 8
	prec.Q1, prec.Q2 = []uint16{256, 512 + 128, 768, 1024, 1280, 1536 + 1}, []uint16{64000, 64001, 64002, 64003, 64004, 65535}
	empty := base
	empty.C1, empty.C2 = []int16{-1, -1, -1, -1, -1, -1}, []int16{-1, -1, -1, -1, -1, -1}
	return map[string]wire.FrameReply{"native": native, "deep": deep, "env": env, "plain env": plainEnv, "precision": prec, "empty": empty}
}

// binframe.js's own checks: hand-built messages of every shape and the
// protocol failures it refuses.
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-163
func TestBinframeJS(t *testing.T) {
	testenv.NeedNode(t)
	cmd := exec.CommandContext(t.Context(), "node", "binframe.test.cjs")
	cmd.Dir = webclient.Dir()
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("ALL PASS")) {
		t.Fatalf("binframe.test.cjs: %v\n%s", err, out)
	}
}
