// ENGMODEL-OWNER-UNIT: FU-DSO-STREAMVIEW

package streamview

import (
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
)

// A PWM line 200 times the rate its stream was planned for never holds the
// owner: its heartbeat goes on, the stream ends by hand or says why it
// ended, and the run can go on. Planned from the decode of the line itself
// the stream is refused, with the rates.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240, REQ-DSO-294, REQ-DSO-222, REQ-DSO-415
func TestHALDecodedStreamOverload(t *testing.T) {
	c, st, _ := midiRig(t)
	st.mu.Lock()
	st.bits = make([]byte, 5000) // 200 kHz at 1 MSa/s, a pulse of two samples and one of three
	for i := range st.bits {
		st.bits[i] = byte(i * 2 / 5 & 1)
	}
	st.mu.Unlock()
	p := midiParams()
	p.Proto, p.Baud = engine.SerPWM, 1000
	ctl := New(HALSource{C: c}, t.Logf)
	if err := ctl.Start(p, engine.StreamManual, 0, "PWM C1"); err != nil {
		t.Fatal(err)
	}
	beats, at := c.Beats(), time.Now()
	for end := at.Add(3 * time.Second); time.Now().Before(end) && ctl.Active(); time.Sleep(10 * time.Millisecond) {
		if now := c.Beats(); now != beats {
			beats, at = now, time.Now()
		} else if time.Since(at) > 2*time.Second {
			t.Fatal("the owner's heartbeat stands still")
		}
	}
	ctl.Stop()
	v := ctl.Snapshot()
	if v.Units == 0 || v.State != Stopped && (v.State != Failed || !strings.Contains(v.Err, "transcript incomplete")) {
		t.Fatalf("after the stop: %+v", v)
	}
	p, err := engine.ParamsFromDecode(p, decode.Result{OK: true, Proto: "pwm", Thr: 128, SPB: 5}, 1e-6)
	if err != nil || p.Baud != 200000 {
		t.Fatalf("planned for %d Hz, %v", p.Baud, err)
	}
	if err := ctl.Start(p, engine.StreamManual, 0, "PWM C1"); err == nil || !strings.Contains(err.Error(), "PWM at 200000 Bd needs a sample every") {
		t.Fatalf("a 200 kHz line on a 1 MSa/s stream: %v", err)
	}
	if v := ctl.Snapshot(); v.State != Failed || v.Err == "" {
		t.Fatalf("the view gives no reason: %+v", v)
	}
}
