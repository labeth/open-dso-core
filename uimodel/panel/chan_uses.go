// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"slices"
	"sync"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SetChannelUses gives the instrument state what reads each channel besides
// the screen.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-135
func (e halEngine) SetChannelUses(uses []string) {
	_ = e.Change(func(st *instrument.State) error {
		st.Uses = uses
		return nil
	})
}

// usesMemo is ChannelUse's answers for a generation of the wanted state:
// every reading of the panel's state asks for each hidden channel, and the
// answer takes a copy of the state and a plan of the board's.
type usesMemo struct {
	sync.Mutex
	made    bool
	gen     uint64
	readers []string // a channel; its length is the scope's channels
	sampled []bool
}

// ChannelUse is what reads channel ch, in the engine's words (the foot's),
// and whether the board's plan for the state captures it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-212
func (e halEngine) ChannelUse(ch int) (readers string, sampled bool) {
	u := e.uses
	if u == nil {
		u = &usesMemo{}
	}
	u.Lock()
	defer u.Unlock()
	if !u.made || u.gen != e.Generation() {
		e.planUses(u)
	}
	if ch < 0 || ch >= len(u.readers) {
		return "", false
	}
	return u.readers[ch], u.sampled[ch]
}

// planUses works u out for the wanted state.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-212
func (e halEngine) planUses(u *usesMemo) {
	st, gen := e.Wanted()
	r := engine.StateRequest(st)
	if e.b != nil {
		if p, err := e.b.Planner().Plan(r); err == nil {
			r = p.Request
		}
	}
	u.made, u.gen = true, gen
	u.readers, u.sampled = engine.ChannelUses(st), make([]bool, len(st.Channels))
	for ch := range u.sampled {
		u.sampled[ch] = slices.Contains(r.Channels, ch)
	}
}

// channelUses is, a channel, what of the panel's reads it besides the
// screen, in the words the bottom bar says after "CH2 Off", "" for nothing;
// the first reader named is the one said. The trigger's own lines the
// engine adds (engine.ChannelUses).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-212
func (c *Controller) channelUses() (uses [maxChans]string) {
	st := c.eng.Snapshot()
	mask := -1
	if m, ok := c.eng.(interface{ MaskChannel() int }); ok && st.MaskMode != 0 {
		mask = m.MaskChannel()
	}
	snd := c.snd.Settings().Ch
	c.mu.Lock()
	defer c.mu.Unlock()
	add := func(why string, chs ...int) {
		for _, ch := range chs {
			if ch = c.chOf(ch); uses[ch] == "" {
				uses[ch] = why
			}
		}
	}
	if c.decProto != framecalc.ProtoOff {
		add("bus decode", c.decChA)
		if framecalc.TwoLine(c.decProto) {
			add("bus decode", c.decChB)
		}
	}
	if c.showMeas || c.ui.ws == wsview.Measure {
		for _, it := range c.meas {
			add("measured", it.ch)
		}
	}
	if c.mathMode != 0 {
		add("math", c.mathCh[0], c.mathCh[1])
	}
	switch c.viewMode {
	case viewXY:
		add("X-Y", c.xyCh[0], c.xyCh[1])
	case viewFFT, viewSpectrogram:
		add("FFT", c.fftSrc)
	case viewSound:
		add("sound", snd)
	}
	if st.BodeMode == engine.BodeOn || c.viewMode == viewBode {
		add("Bode", st.BodeRef, st.BodeDut)
	}
	if mask >= 0 {
		add("mask test", mask)
	}
	if c.stack != nil || c.maskBuilding {
		add("master", st.TrigSource)
	}
	if c.ui.ws == wsview.Compare && (c.refs[0].has || c.refs[1].has) {
		add("compared", st.TrigSource)
	}
	if c.srActive {
		add("super-res", c.srCh)
	}
	return uses
}

// syncUses tells the engine what the panel reads when that changed: at
// every input and tick, so a reader set from a page or SCPI counts too.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-212
func (c *Controller) syncUses() {
	uses := c.channelUses()
	c.usesMu.Lock()
	defer c.usesMu.Unlock()
	if uses == c.usesSent {
		return
	}
	c.usesSent = uses
	c.eng.SetChannelUses(append([]string(nil), uses[:c.nch]...))
}

// hiddenUseNote is what a channel switched off is still sampled for, or what
// stops with it on a board that does not capture it, "" when nothing reads
// it.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) hiddenUseNote(ch int) string {
	c.syncUses()
	why, sampled := c.eng.ChannelUse(c.chOf(ch))
	switch {
	case why == "":
		return ""
	case !sampled:
		return why + " stops"
	}
	return "still sampled: " + why
}

// sayHiddenKnob says that the knob just turned works a channel that is
// switched off: it is set all the same, for whatever reads it, with no trace
// to show that.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) sayHiddenKnob(ch int) {
	c.mu.Lock()
	on := c.chDisp[ch]
	c.mu.Unlock()
	if !on {
		c.toast(fmt.Sprintf("CH%d is off: it is set, press CH%d to show it", ch+1, ch+1), noticeFor)
	}
}
