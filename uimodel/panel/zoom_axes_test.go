// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// SPECTRUM's zoom is along frequency, the other workspaces' along time:
// neither carries over, and each is back with its workspace.
// TRLC-LINKS: REQ-DSO-213
func TestSpectrumKeepsItsOwnZoom(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	boardKey(c, KeyTdivPush) // SCOPE: 10x about the trigger
	boardKnob(c, KnobHorizPos, 2)
	z, off := c.zoom, c.zoomOff
	if z <= 1 || off == 0 {
		t.Fatalf("SCOPE zoom %d at %g", z, off)
	}
	boardKey(c, KeyF3)
	r.show(toneFrame(""))
	if c.zoom != 1 || c.zoomOff != 0 {
		t.Fatalf("the FFT opened on SCOPE's zoom: %d at %g", c.zoom, c.zoomOff)
	}
	boardKey(c, KeyTdivPush)
	fz, foff := c.zoom, c.zoomOff
	if fz <= 1 {
		t.Fatal("no FFT zoom")
	}
	boardKey(c, KeyF1)
	if c.zoom != z || c.zoomOff != off {
		t.Fatalf("back in SCOPE: zoom %d at %g, was %d at %g", c.zoom, c.zoomOff, z, off)
	}
	boardKey(c, KeyF4)
	if c.zoom != z {
		t.Fatalf("MEASURE: zoom %d, SCOPE's was %d", c.zoom, z)
	}
	boardKey(c, KeyF3)
	if c.zoom != fz || c.zoomOff != foff {
		t.Fatalf("back in SPECTRUM: zoom %d at %g, was %d at %g", c.zoom, c.zoomOff, fz, foff)
	}
	boardKey(c, KeyDefaultSetup, KeyF1)
	if c.zoom != 1 {
		t.Fatalf("Default Setup left a zoom of %d in SCOPE", c.zoom)
	}
}
