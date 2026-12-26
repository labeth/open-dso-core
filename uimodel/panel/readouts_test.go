// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"bytes"
	"slices"
	"strings"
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

// chooseEight chooses eight readouts, more than MEASURE has rows for.
// TRLC-LINKS: REQ-DSO-217
func (r *viewRig) chooseEight() {
	r.t.Helper()
	r.c.clearMeas()
	for p := range 4 {
		r.c.setMeasParam(p, 3)
	}
	r.show(toneFrame(""))
}

// measTool is the tool line's Adjust and its push.
// TRLC-LINKS: REQ-DSO-213
func measTool(p *wsview.MeasPane) string { return p.Tool[0].Job + " / " + p.Tool[1].Job }

// MEASURE with more readouts chosen than it has rows says which it shows, and
// Adjust brings every other one: at once with the cursors off, and with them on
// as the job its push gives it after cursor B.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-217
func TestEveryReadoutIsReached(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	tapKey(c, KeyF4)
	r.chooseEight()
	var all []string
	for _, it := range c.snap().meas {
		all = append(all, "CH"+itoa(it.ch+1)+" "+measParams[it.param].short)
	}
	page := func(top int, says string) {
		t.Helper()
		p := c.View().Meas
		var got []string
		for _, q := range p.Stats {
			got = append(got, q.Name)
			if q.Now == "" || q.Now == "—" {
				t.Errorf("%s reads nothing", q.Name)
			}
		}
		if !slices.Equal(got, all[top:top+wsview.MeasRows]) || p.More != says {
			t.Errorf("shown %q %q, want %q %q", got, p.More, all[top:top+wsview.MeasRows], says)
		}
	}
	tool := func(want string) {
		t.Helper()
		if got := measTool(c.View().Meas); got != want {
			t.Errorf("the tool line says %q, want %q", got, want)
		}
	}
	page(0, "1–5 of 8")
	tool("readouts / time cursors")
	boardKnob(c, KnobAdjust, 2)
	page(2, "3–7 of 8")
	boardKnob(c, KnobAdjust, 9)
	page(3, "4–8 of 8")
	boardKnob(c, KnobAdjust, -9)
	page(0, "1–5 of 8")

	tapKey(c, KeyAdjustPush) // the time cursors on
	at := c.snap().curX
	tool("cursor A / cursor B")
	tapKey(c, KeyAdjustPush)
	tool("cursor B / readouts")
	tapKey(c, KeyAdjustPush)
	tool("readouts / cursor A")
	if n := c.View().Notice; !strings.HasPrefix(n, "Adjust: readouts") {
		t.Errorf("the push says %q", n)
	}
	boardKnob(c, KnobAdjust, 3)
	page(3, "4–8 of 8")
	if c.snap().curX != at {
		t.Error("scrolling the readouts moved a cursor")
	}
	tapKey(c, KeyAdjustPush)
	tool("cursor A / cursor B")

	c.setMeasParam(0, 0) // six left
	r.show(toneFrame(""))
	r.show(toneFrame("")) // the first after a change of the list is not counted
	all = slices.DeleteFunc(all, func(n string) bool { return strings.HasSuffix(n, " Freq") })
	page(1, "2–6 of 6")
	c.setMeasParam(1, 1) // five: they all fit
	if p := c.View().Meas; len(p.Stats) != 5 || p.More != "" {
		t.Errorf("five readouts: %d shown, %q", len(p.Stats), p.More)
	}
	tool("cursor A / cursor B")
}
