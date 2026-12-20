// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// eventPanel is a board's front panel as the panel loop reads it: its
// events come through Events, its lamps are the names SetLamps lit last.
type eventPanel struct {
	ev chan hal.InputEvent
	mu sync.Mutex
	on []string
}

// TRLC-LINKS: REQ-DSO-135
func (p *eventPanel) Events() <-chan hal.InputEvent { return p.ev }

// TRLC-LINKS: REQ-DSO-135
func (p *eventPanel) SetLamps(on []string) error {
	p.mu.Lock()
	p.on = slices.Clone(on)
	p.mu.Unlock()
	return nil
}

// lit reports whether the lamp named name is lit.
func (p *eventPanel) lit(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Contains(p.on, name)
}

// press is a key pressed and released on the panel, as a board reports it
// (and as the simulated board's bench injects a key): the press, then the
// release. It returns once the loop has run both.
func (p *eventPanel) press(name string) {
	p.ev <- hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: name, Down: true}
	p.ev <- hal.InputEvent{Source: hal.FromPanel, Kind: hal.KeyEvent, Key: name}
	// The channel is unbuffered and the loop runs one event at a time: this
	// event taken means the release before it has run.
	p.ev <- hal.InputEvent{Source: hal.FromPanel, Kind: hal.Overload}
}

// A channel's key on the scope's panel loop switches the channel on or off,
// its lamp following, and leaves any sheet as it is; the key's release does
// nothing. The V/DIV push opens the channel's tab and closes it again.
// Two-channel and four-channel panels alike.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func TestChannelKeysOnThePanelLoop(t *testing.T) {
	for _, chans := range []int{2, 4} {
		t.Run(fmt.Sprintf("%dch", chans), func(t *testing.T) {
			c, m, _ := halRig(t, chans)
			p := &eventPanel{ev: make(chan hal.InputEvent)}
			stop := make(chan struct{})
			done := make(chan struct{})
			go func() { c.Run(stop, p); close(done) }()
			t.Cleanup(func() { close(stop); <-done })

			sheet := func() (bool, string) {
				st := c.PanelStatus()
				return st.Sheet.Open, st.Sheet.Tab
			}
			on := func(ch int) bool { return m.State().Channels[ch].On }
			p.press("ch1vdivpush") // settle: the lamps of the state above
			p.press("ch1vdivpush")

			for ch := range chans {
				name := fmt.Sprintf("ch%d", ch+1)
				if !on(ch) || !p.lit(name) {
					t.Fatalf("%s at the start: on %v, lamp %v", name, on(ch), p.lit(name))
				}
				p.press(name) // on → off
				if on(ch) || p.lit(name) {
					t.Fatalf("%s key on a channel on: on %v, lamp %v", name, on(ch), p.lit(name))
				}
				if open, _ := sheet(); open {
					t.Fatalf("%s key opened a sheet", name)
				}
				p.press(name) // off → on
				if !on(ch) || !p.lit(name) {
					t.Fatalf("%s key on a channel off: on %v, lamp %v", name, on(ch), p.lit(name))
				}

				p.press(name + "vdivpush") // the channel's tab
				if open, tab := sheet(); !open || tab != name {
					t.Fatalf("%s V/DIV push: sheet open %v tab %q", name, open, tab)
				}
				p.press(name) // off with its tab open: the tab stays
				if open, tab := sheet(); !open || tab != name || on(ch) {
					t.Fatalf("%s key on its tab: sheet open %v tab %q, on %v", name, open, tab, on(ch))
				}
				p.press(name)
				p.press(name + "vdivpush") // again: the tab closes
				if open, _ := sheet(); open || !on(ch) {
					t.Fatalf("%s V/DIV push again: sheet open %v, on %v", name, open, on(ch))
				}
			}
		})
	}
}

// The 2 key switching off the trigger's channel moves the trigger to C1,
// and its notice says so.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func TestChannelKeyMovesTheTrigger(t *testing.T) {
	c, m, _ := halRig(t, 2)
	if err := m.Change(func(st *instrument.State) error {
		return st.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: 1}, len(st.Channels))
	}); err != nil {
		t.Fatal(err)
	}
	c.Input(key(KeyCh2))
	if src := m.State().Trigger.Source(); src.Index != 0 || m.State().Channels[1].On {
		t.Fatalf("2 on the trigger's channel: source %+v, C2 on %v", src, m.State().Channels[1].On)
	}
	if n := c.View().Notice; n != "CH2 off, trigger on C1" {
		t.Fatalf("notice %q", n)
	}
	c.Input(key(KeyCh2))
	if n := c.View().Notice; n != "CH2 on" || m.State().Trigger.Source().Index != 0 {
		t.Fatalf("2 again: notice %q, source %+v", n, m.State().Trigger.Source())
	}
}
