// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/labeth/open-dso-core/testenv"
)

// The page's cutEdges and its SPI record alignment take from a cut record
// what the scope's take.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestJSCutEdgesParity(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	type span struct {
		I0   int    `json:"i0"`
		I1   int    `json:"i1"`
		Text string `json:"text"`
		Kind string `json:"kind"`
		Val  int    `json:"val"`
	}
	type res struct {
		Proto string         `json:"proto"`
		OK    bool           `json:"ok"`
		Spans []span         `json:"spans"`
		Meta  map[string]any `json:"meta"`
	}
	type vec struct {
		R         res   `json:"r"`
		N         int   `json:"n"`
		Clk, Data []int `json:",omitempty"`
	}
	conv := func(ss []Span) []span {
		out := []span{}
		for _, s := range ss {
			out = append(out, span(s))
		}
		return out
	}
	var in []vec
	var want [][]span
	for proto := range cutRules {
		for _, lead := range []int{0, 30, 120, 700} {
			for _, end := range []int{0, 30, 120, 700} {
				at := lead
				var ss []Span
				for range 3 {
					ss = append(ss, Span{at, at, "S", kindSOF, 0}, Span{at, at + 100, "12", kindData, 0x12}, Span{at + 100, at + 200, "34", kindData, 0x34})
					at += 200 + lead
				}
				r := Result{OK: true, Proto: proto, Spans: ss, SPB: 20}
				n := at - lead + end + 1
				in = append(in, vec{R: res{proto, true, conv(ss), map[string]any{"spb": 20}}, N: n})
				want = append(want, conv(CutEdges(r, n).Spans))
			}
		}
	}
	burst := func(cut, tail int) (clk, data []uint8, ic, id []int) {
		for i := range 48 * 10 {
			c, d := 20, 20
			if i%10 >= 5 {
				c = 200
			}
			if (i/10)%3 == 0 {
				d = 200
			}
			clk, data = append(clk, uint8(c)), append(data, uint8(d))
		}
		for range tail {
			clk, data = append(clk, 20), append(data, 20)
		}
		clk, data = clk[cut:], data[cut:]
		for i := range clk {
			ic, id = append(ic, int(clk[i])), append(id, int(data[i]))
		}
		return clk, data, ic, id
	}
	for _, cut := range []int{0, 10, 37, 95, 160} {
		for _, tail := range []int{0, 8, 60} {
			clk, data, ic, id := burst(cut, tail)
			in = append(in, vec{N: len(clk), Clk: ic, Data: id})
			want = append(want, conv(SPI(clk, data, 1e-6, SPICfg{MSB: true, Record: true}).Spans))
		}
	}
	blob, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	jf := filepath.Join(t.TempDir(), "cut.json")
	if err := os.WriteFile(jf, blob, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const D = require(process.argv[1]);
const vs = JSON.parse(require("fs").readFileSync(process.argv[2]));
console.log(JSON.stringify(vs.map(v => (v.Clk ? D.decodeSPI(v.Clk, v.Data, 1e-6, { record: true }) : D.cutEdges(v.r, v.n)).spans
  .map(s => ({ i0: s.i0, i1: s.i1, text: s.text, kind: s.kind, val: s.val || 0 })))));`
	js, err := filepath.Abs(filepath.Join(testenv.WebDir(t), "decode.js"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), node, "-e", script, js, jf).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got [][]span
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("vector %d (%s, n %d):\n js %v\n go %v", i, in[i].R.Proto, in[i].N, got[i], want[i])
		}
	}
}
