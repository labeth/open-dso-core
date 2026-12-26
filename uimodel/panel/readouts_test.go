// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"bytes"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// picture is the LCD's picture as the scope stands, without its notices.
// TRLC-LINKS: REQ-DSO-217
func (r *viewRig) picture() []byte {
	r.t.Helper()
	r.c.mu.Lock()
	r.c.ui.notice, r.c.ui.remote = "", ""
	r.c.mu.Unlock()
	r.c.OnFrame(r.f)
	render.ResetShellHold()
	sf := render.NewImage565(&render.Metrics800x480)
	render.Render(sf, r.f, r.hud())
	return bytes.Clone(sf.Pix)
}

// Readouts = On shows each measurement of the MEAS tab on SCOPE's picture, and
// Off none: Vpp and frequency, which the picture always tells, change nothing.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217, REQ-DSO-332
func TestReadoutsOnShowsTheChosen(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	plain := r.picture()
	for i, p := range measParams {
		c.clearMeas()
		c.setMeasParam(i, 1)
		c.SheetSet("meas.readouts", nil, "Off")
		if !bytes.Equal(r.picture(), plain) {
			t.Errorf("%s chosen, Readouts off: the picture changed", p.label)
		}
		c.SheetSet("meas.readouts", nil, "On")
		always := i == mPkpk || i == mFreq
		if same := bytes.Equal(r.picture(), plain); same != always {
			t.Errorf("%s chosen, Readouts on: the picture without it is the same: %v, want %v", p.label, same, always)
		}
	}
}

// A mean or an RMS on SCOPE's picture has its samples read, as in MEASURE;
// Readouts off, or another view, asks for none.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-010
func TestAMeanOnThePictureIsRead(t *testing.T) {
	c := newViewRig(t).c
	c.setMeasParam(measIndex(measMean), 1)
	if !showsMoments(c.snap()) {
		t.Error("SCOPE shows a mean and nobody reads it")
	}
	c.SetMeasOn(false)
	if showsMoments(c.snap()) {
		t.Error("Readouts off: the mean's samples are still asked for")
	}
	c.SetMeasOn(true)
	c.showView(1)
	if showsMoments(c.snap()) {
		t.Error("X-Y shows no readouts, and the mean's samples are asked for")
	}
	c.switchWS(wsview.Bus)
	if showsMoments(c.snap()) {
		t.Error("BUS shows no readouts, and the mean's samples are asked for")
	}
}
