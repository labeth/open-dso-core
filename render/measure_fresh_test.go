// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math/rand"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// The readouts of a picture are its own record's: a bus line idle in one
// record and busy in the next, drawn within the refresh, reads the busy
// one's swing; a noisy level's reading stands until the refresh while the
// scope runs, and a stopped scope's is exact.
// TRLC-LINKS: REQ-DSO-021
func TestReadoutIsThePicturesRecord(t *testing.T) {
	const n = 2048
	frame := func(seq uint64, lo, hi uint8) *sample.Frame {
		f := &sample.Frame{WinPoints: n, SampleS: 1e-8, Seq: seq, ContentID: seq, Flags: sample.Ordered, Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}}}
		for i := range f.Codes8(0) {
			f.Codes8(0)[i] = lo
			if i/64%2 == 1 {
				f.Codes8(0)[i] = hi
			}
		}
		return f
	}
	hud := HUD{Ch: [MaxChans]Channel{{VdivV: 1, Probe: 1}}, SampleS: 1e-8, Running: true}
	idle := chanMeasure(frame(9001, 100, 110), hud, 0)
	busy := chanMeasure(frame(9002, 80, 180), hud, 0)
	if got, want := busy.Vpp/idle.Vpp, 10.0; got < want-0.01 || got > want+0.01 {
		t.Errorf("the busy record reads %.3f V after the idle one's %.3f V", busy.Vpp, idle.Vpp)
	}
	if m := chanMeasure(frame(9003, 81, 179), hud, 0); m != busy {
		t.Errorf("a record like the last within the refresh was measured again")
	}
	hud.Running = false
	if m := chanMeasure(frame(9004, 81, 179), hud, 0); m == busy {
		t.Errorf("a stopped scope shows the record before's reading")
	}
	refiltered := frame(9004, 60, 200) // the stopped record filtered again: published as it was, its content another
	refiltered.ContentID = 9005
	if m := chanMeasure(refiltered, hud, 0); m.Vpp < 1.3*idle.Vpp*10 {
		t.Errorf("the record filtered again reads %.3f V, the reading before", m.Vpp)
	}
}

// SCOPE's readings are of the settings of now: none of a live record from before
// a change or taken while the input settled, whose measurement is kept for no
// later picture either. A stopped record keeps its own.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-021
func TestReadingsOfTheSettingsOfNow(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	f := measFrame(rng, 900001)
	f.ScaleGen = 7
	hud := HUD{SampleS: 1e-6, ScaleGen: 7, Running: true}
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Show: true}
	reads := func() bool { return string(appendFreq(nil, f, hud, 0)) != "— Hz" }
	if !reads() {
		t.Fatal("no reading of a record at the settings")
	}
	hud.ScaleGen = 8
	if reads() {
		t.Error("a reading of the settings before")
	}
	hud.Running = false
	if !reads() {
		t.Error("a stopped record lost its reading")
	}
	hud.Running, hud.ScaleGen, f.Status.Unsettled = true, 7, true
	if reads() {
		t.Error("a reading while the input settles")
	}
	f.Seq++
	chanMeasure(f, hud, 0) // for the layout
	if measSlots[0].seq == f.Seq {
		t.Error("the measurement of a settling input is kept")
	}
}
