package session

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// A raw record as a two-channel 8-bit scope serves it reads as its frame,
// codes or precision words, and its shown frame's measurements are what it
// reports.
// TRLC-LINKS: REQ-DSO-295
func TestCaptureReadsFrames(t *testing.T) {
	served := func(fill func(f *wire.Frame)) []byte {
		t.Helper()
		var f wire.Frame
		fill(&f)
		b, err := wire.EncodeFrame2(&f)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	hdr := wire.FrameReply{Seq: 7, EdgeX: 2.5, SampleS: 2e-9, Cols: 4, Vpc1: 0.04, Vpc2: 0.08, Off1V: 0.1}
	codes := [2][]uint8{{128, 153, 178, 128}, {100, 110, 120, 130}}
	f, err := frameOfWire(served(func(f *wire.Frame) { f.FromRecord(hdr, codes, [2][]uint16{}) }))
	if err != nil {
		t.Fatal(err)
	}
	if f.Seq != 7 || f.SampleS != 2e-9 || f.TriggerAt != 2.5 || f.Len() != 4 || len(f.Traces) != 2 {
		t.Fatalf("frame %+v", f)
	}
	if got := f.Traces[0].Codes8; !slices.Equal(got, codes[0]) {
		t.Errorf("C1 codes %v", got)
	}
	words := []uint16{128 << 8, 130<<8 | 0x90, 1, 2}
	if f, err = frameOfWire(served(func(f *wire.Frame) { f.FromRecord(hdr, codes, [2][]uint16{words, words}) })); err != nil {
		t.Fatal(err)
	}
	if tr := f.Traces[0]; !slices.Equal(tr.Codes16, words) || tr.Format.Frac != 8 {
		t.Errorf("precision words %v, format %+v", tr.Codes16, tr.Format)
	}
	if _, err := frameOfWire(served(func(f *wire.Frame) { f.FromRecord(wire.FrameReply{Unchanged: true}, [2][]uint8{}, [2][]uint16{}) })); err == nil {
		t.Error("an unchanged reply read as a record")
	}

	shown := served(func(f *wire.Frame) {
		f.FromReply(wire.FrameReply{
			Seq: 7, Cols: 2, C1: []int16{1, 2}, C2: []int16{3, 4},
			M1: &measure.Result{Vpp: 3.3, Overshoot: 11}, M2: &measure.Result{Vpp: 1},
		})
	})
	if headerSeq(shown) != 7 || headerSeq(shown[:9]) != 0 {
		t.Errorf("seq %d", headerSeq(shown))
	}
	s := Snapshot{}
	allMeasures(s, shown)
	for k, want := range map[string]float64{"fmeas.ch1.vpp": 3.3, "fmeas.ch1.overshoot": 11, "fmeas.ch2.vpp": 1} {
		if v, ok := numOf(s[k]); !ok || v != want {
			t.Errorf("%s %v, want %g", k, s[k], want)
		}
	}
}

// What a scope measured on its edge windows, which its raw record does not
// hold, is left out of a replay's comparison while the replay has no such
// windows (its flag unset), and compared like the rest once it has; every
// other field is compared exactly.
// TRLC-LINKS: REQ-DSO-295
func TestEdgeWindowFieldsOfAReplay(t *testing.T) {
	f := &CaptureFile{Reported: Snapshot{
		"fmeas.ch1.edge_shape": {V: true}, "fmeas.ch1.rise_s": num(4e-9), "fmeas.ch1.overshoot": num(13),
		"fmeas.ch1.freq": num(1e5), "fmeas.ch2.edge_shape": {V: false}, "fmeas.ch2.rise_s": num(0),
	}}
	got := Snapshot{
		"fmeas.ch1.edge_shape": {V: false}, "fmeas.ch1.rise_s": num(0), "fmeas.ch1.overshoot": num(0),
		"fmeas.ch1.freq": num(1e5), "fmeas.ch2.edge_shape": {V: false}, "fmeas.ch2.rise_s": num(0),
	}
	want := []string{"fmeas.ch1.edge_shape", "fmeas.ch1.overshoot", "fmeas.ch1.rise_s"}
	if w := f.FromEdgeWindows(got); !slices.Equal(w, want) {
		t.Fatalf("edge-window fields %v, want %v", w, want)
	}
	if bad := f.Mismatches(got); len(bad) != 0 {
		t.Fatalf("mismatches %v", bad)
	}
	got["fmeas.ch1.freq"] = num(2e5)
	if bad := f.Mismatches(got); len(bad) != 1 {
		t.Fatalf("a record's own field differing: mismatches %v", bad)
	}
	got["fmeas.ch1.freq"], got["fmeas.ch1.edge_shape"] = num(1e5), Value{V: true}
	if w, bad := f.FromEdgeWindows(got), f.Mismatches(got); len(w) != 0 || len(bad) != 2 {
		t.Fatalf("a replay with edge windows: skipped %v, mismatches %v", w, bad)
	}
}
