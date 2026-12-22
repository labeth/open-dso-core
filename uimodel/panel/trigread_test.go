// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The trigger channel's frequency is in every screen's view, the focus view
// and a scope with that channel off included: of the hardware counter where
// it counts that channel, else of the record; a frame passed over by the
// pacing is measured when it stays.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-009
func TestTriggerFrequencyOnEveryScreen(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	if got := c.View().TrigFreq; got != "— Hz" {
		t.Errorf("before a frame: %q", got)
	}
	for i := range softkeys {
		tapKey(c, softkeys[i])
		r.clk.advance(time.Second)
		r.show(toneFrame(""))
		for _, focus := range []bool{false, true} {
			if focus {
				tapKey(c, KeyDisplay)
			}
			if v := c.View(); v.TrigFreq != "1.00 kHz" || v.TrigCh != 0 {
				t.Errorf("%s, focus %v: CH%d %q", wsview.Names[i], focus, v.TrigCh+1, v.TrigFreq)
			}
		}
	}
	r.eng.set(func(st *instrument.Stats) {
		st.Counter = &instrument.CounterReading{Source: 0, FreqHz: 2e6, Valid: true}
	})
	if got := c.View().TrigFreq; got != "2.00 MHz" {
		t.Errorf("the hardware counter: %q", got)
	}
	r.eng.set(func(st *instrument.Stats) { st.Counter = &instrument.CounterReading{Source: 1, FreqHz: 5, Valid: true} })
	if got := c.View().TrigFreq; got != "1.00 kHz" {
		t.Errorf("the counter on another channel: %q", got)
	}

	c.amu.Lock()
	c.ana.trig.hz = 0
	c.amu.Unlock()
	f := toneFrame("")
	r.show(f) // too soon after the last
	if got := c.View().TrigFreq; got != "— Hz" {
		t.Fatalf("not paced: %q", got)
	}
	r.clk.advance(trigFreqEvery)
	c.OnFrame(f)
	if got := c.View().TrigFreq; got != "1.00 kHz" {
		t.Errorf("a frame that stays: %q", got)
	}
}

// Readings are stale while the scope waits: at once with a Single armed, in
// NORMAL once a capture is overdue, never stopped or running freely.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-011
func TestReadingsStaleWhileWaiting(t *testing.T) {
	r := newViewRig(t)
	we := &waitEng{fakeEng: r.eng.fakeEng}
	c := r.c
	c.eng = we
	for _, x := range []struct {
		name              string
		run, single, norm bool
		since             time.Duration
		want              bool
	}{
		{"Auto", true, false, false, 9 * time.Second, false},
		{"Normal, triggering", true, false, true, time.Millisecond, false},
		{"Normal, waiting", true, false, true, 9 * time.Second, true},
		{"Single armed", true, true, true, time.Millisecond, true},
		{"stopped", false, false, true, 9 * time.Second, false},
	} {
		r.eng.set(func(st *instrument.Stats) { st.Running, st.Single, st.Norm = x.run, x.single, x.norm })
		we.since = x.since
		if got := c.View().Stale; got != x.want {
			t.Errorf("%s: stale %v", x.name, got)
		}
	}
}

// The sheet's small picture has the trigger: its level on the source's scale
// and its place, marked while their rows are highlighted; a type that does
// not trigger at Level has no line.
// TRLC-LINKS: REQ-DSO-212
func TestSheetPreviewHasTheTrigger(t *testing.T) {
	c, _, _ := halRig(t, 2)
	c.lv.SetTrigLevel(1.5, 0) // at 1 V/div
	c.eng.SetTrigPosFrac(0.3)
	goRow(t, c, "trig.level")
	m := c.View().Sheet.Trig
	if m == nil || !m.HasLevel || m.Ch != 0 || m.LevelDiv < 1.4 || m.LevelDiv > 1.6 || m.PosFrac != 0.3 || !m.Row || !strings.HasPrefix(m.Level, "1.5") {
		t.Fatalf("the level's row: %+v", m)
	}
	goRow(t, c, "time.trig_pos")
	if m = c.View().Sheet.Trig; m.Row || !m.PosRow {
		t.Errorf("the position's row: %+v", m)
	}
	c.SheetSet("trig.type", nil, "Pulse")
	if m = c.View().Sheet.Trig; m.HasLevel {
		t.Error("a pulse trigger draws a level line")
	}
}

// A byte with a framing error marks its packet, in the strip and the list.
// TRLC-LINKS: REQ-DSO-214
func TestPacketWithABadByteIsMarked(t *testing.T) {
	q := Packet{Bytes: []byte{1, 2}, ByteErr: []bool{false, true}, Complete: true}
	marks, _ := (&anaState{}).packetMarks([]Packet{q, {Bytes: []byte{3}, ByteErr: []bool{false}}}, -1, nil)
	if !marks[0].Err || marks[1].Err {
		t.Errorf("marks %+v", marks)
	}
	if bl := busLineOf(&busLineMem{}, busListLine{}, q, -1, false, nil, "uart"); !bl.Bad || bl.Fault != "" {
		t.Errorf("line %+v", bl)
	}
}
