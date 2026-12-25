// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/testenv"
)

// pagePacket is a packet as webclient/packets.js holds it.
type pagePacket struct {
	I0       int    `json:"i0"`
	I1       int    `json:"i1"`
	Bytes    []int  `json:"bytes"`
	ByteErr  []bool `json:"byteErr"`
	Addr     int    `json:"addr"`
	HasAddr  bool   `json:"hasAddr"`
	Read     bool   `json:"read"`
	Complete bool   `json:"complete"`
	Err      string `json:"err"`
}

// pageCase is a record, the settings it is decoded with there and here, and
// the packets the scope lists of it.
type pageCase struct {
	name   string
	c1, c2 []uint8
	sr     float64
	p      framecalc.DecodeParams
	cfg    map[string]any
}

// packets are the packets of the case's record as the scope's screen lists
// them, and the vector the browser's side reads the same from.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-073
func (c *pageCase) packets() ([]Packet, map[string]any) {
	n := len(c.c1)
	f := &sample.Frame{Content: sample.RawFullRate, SampleS: 1 / c.sr, WinPoints: n, Traces: []sample.Trace{{Codes8: c.c1, Valid: n}}}
	if c.c2 != nil {
		f.Traces = append(f.Traces, sample.Trace{Ch: 1, Codes8: c.c2, Valid: n})
	}
	r := framecalc.Decode(f, c.p)
	ints := func(b []uint8) []int {
		out := make([]int, len(b))
		for i, v := range b {
			out[i] = int(v)
		}
		return out
	}
	v := map[string]any{
		"name": c.name, "proto": r.Proto, "codes": ints(c.c1), "codes2": ints(c.c2), "colT": 1 / c.sr, "cfg": c.cfg,
		"ok": r.OK, "bytes": append([]int{}, r.Bytes...), "text": r.Text,
	}
	var ps []Packet
	if r.OK {
		ps = Packets(r, n)
	}
	out := make([]pagePacket, len(ps))
	for i, p := range ps {
		out[i] = pagePacket{p.I0, p.I1, ints(p.Bytes), append([]bool{}, p.ByteErr...), p.Addr, p.HasAddr, p.Read, p.Complete, p.Err}
	}
	v["packets"] = out
	return ps, v
}

// pageCheck reads the vectors with the browser's decoders and packets.js.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-073
func pageCheck(t *testing.T, vecs []map[string]any) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		testenv.NeedNode(t)
		return
	}
	blob, err := json.Marshal(vecs)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "vecs.json")
	if err := os.WriteFile(f, blob, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), node, filepath.Join(testenv.WebDir(t), "decparity_check.mjs"), f).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ALL PARITY OK") {
		t.Errorf("the page lists other packets: %v\n%s", err, out)
	}
}

// TestPagePacketsMatch: the packets the page lists of a record are the
// scope's, their places, bytes, error marks, addresses, faults and cut marks:
// for every bus the generators write, whole, with the record beginning and
// ending inside the traffic, and with stretches of the line turned over, which
// give the frames bytes and checks that are wrong, refused or missing.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-073
func TestPagePacketsMatch(t *testing.T) {
	var vecs []map[string]any
	for _, proto := range synth.Protocols() {
		for _, s := range synth.Variants(proto.Proto) {
			b, err := synth.Make(s, 0)
			if err != nil {
				t.Fatal(err)
			}
			if b, err = synth.Make(s, b.NaturalSR); err != nil {
				t.Fatal(err)
			}
			c := pageCase{name: b.Spec.String(), c1: b.Lines[0].Codes(), sr: b.NaturalSR}
			if len(b.Lines) > 1 {
				c.c2 = b.Lines[1].Codes()
			}
			if len(c.c1) > 400000 { // minutes of a slow bus: its grouping is no other
				c.c1 = c.c1[:400000]
				if c.c2 != nil {
					c.c2 = c.c2[:400000]
				}
			}
			set := b.Spec.Set
			c.p = framecalc.DecodeParams{Proto: framecalc.ProtoOf(b.Proto), ChB: 1, Format: "hex", Parity: set["parity"], Inverted: set["inverted"] == "1"}
			c.cfg = map[string]any{
				"fmt": "hex", "format": "hex", "parity": c.p.Parity, "inverted": c.p.Inverted, "ieee": true, "msb": true, "record": true,
			}
			if b.Proto == protoUART && c.p.Parity == "" {
				c.cfg["parity"] = "none"
			}
			if b.Proto == "spi" {
				c.p.CPOL, c.p.CPHA = set["mode"] >= "2", set["mode"] == "1" || set["mode"] == "3"
				c.cfg["cpol"], c.cfg["cpha"] = c.p.CPOL, c.p.CPHA
			}
			if b.Proto == protoOneWire && set["overdrive"] == "1" {
				c.p.Baud, c.cfg["overdrive"] = 125000, true
			}
			n := len(c.c1)
			for _, cut := range [][2]int{{0, n}, {n * 3 / 10, n}, {0, n * 7 / 10}, {n * 45 / 100, n * 85 / 100}} {
				q := c
				q.name += " " + strings.Join(strings.Fields(strings.Trim(jsonText(cut), "[]")), "")
				q.c1 = c.c1[cut[0]:cut[1]]
				if c.c2 != nil {
					q.c2 = c.c2[cut[0]:cut[1]]
				}
				_, v := q.packets()
				if v["proto"] == "" {
					t.Errorf("%s: no decoder", q.name)
					continue
				}
				vecs = append(vecs, v)
			}
			for k := range 6 { // the k-th of six stretches of the last line turned over, longer and longer
				q := c
				q.name += " spoiled " + jsonText(k)
				l := &q.c1
				if c.c2 != nil {
					l = &q.c2
				}
				*l = append([]uint8{}, *l...)
				at := n * (2*k + 3) / 16
				for i := at; i < min(n, at+n*(k+1)/400+1); i++ {
					(*l)[i] = 255 - (*l)[i]
				}
				_, v := q.packets()
				vecs = append(vecs, v)
			}
		}
	}
	pageCheck(t, vecs)
}

// jsonText is v as JSON.
// TRLC-LINKS: REQ-DSO-214
func jsonText(v any) string {
	b, _ := json.Marshal(v) //nolint:errchkjson // plain numbers
	return string(b)
}
