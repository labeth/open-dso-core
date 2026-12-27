// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
)

// The panel snapshot's fingerprint: publish counts Seq on when it moves.
// Every field of Status is written in, its nested ones too, each list and
// text after its length; TestStatusSigEveryField fails for one left out.

// flag hashes b.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) flag(b bool) {
	x := uint64(*h)
	if b {
		x ^= 1
	}
	*h = sig64(x * 1099511628211)
}

// num hashes v.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) num(v int) { h.u64(uint64(v)) } //nolint:gosec // G115: a hash input: the bits count, not the sign

// flt hashes v by its bits.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) flt(v float64) { h.u64(math.Float64bits(v)) }

// text hashes s after its length.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) text(s string) {
	h.num(len(s))
	h.str(s)
}

// texts hashes a list.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) texts(l []string) {
	h.num(len(l))
	for _, s := range l {
		h.text(s)
	}
}

// fltp hashes a number that may be absent.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) fltp(p *float64) {
	h.flag(p != nil)
	if p != nil {
		h.flt(*p)
	}
}

// status hashes the panel snapshot.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) status(st *Status) {
	h.u64(st.Seq)
	h.u64(st.SheetsSeq)
	h.flag(st.AutosetBusy)
	h.text(st.AutosetMsg)
	h.text(st.Workspace)
	h.text(st.WorkspaceID)
	h.text(st.View)
	h.texts(st.Views[:])
	h.text(st.Mode)
	h.sheet(&st.Sheet)
	for i := range st.FKeys {
		k := &st.FKeys[i]
		h.text(k.Label)
		h.text(k.Value)
		h.flag(k.Sel)
		h.flag(k.Dim)
	}
	h.num(len(st.Tool))
	for _, t := range st.Tool {
		h.text(t.Knob)
		h.text(t.Job)
	}
	h.text(st.AdjustRow)
	h.text(st.Again)
	h.text(st.AgainNext)
	h.text(st.Notice)
	h.text(st.Remote)
	h.flag(st.Picker.Open)
	h.text(st.Picker.Mode)
	h.texts(st.Picker.Tokens)
	h.num(st.Picker.Cursor)
	h.text(st.Picker.KeySet)
	h.text(st.Picker.Key)
	h.num(int(st.Lamps))
	h.texts(st.LampsLit)
	h.display(&st.Display)
	h.text(st.Screen)
	h.u64(st.AutosetDone)
	h.texts(st.AutosetChanged)
	h.flag(st.AutosetUndo)
	h.u64(st.StatsZeroed)
	for _, r := range st.Refs {
		h.flag(r.Has)
		h.flag(r.Show)
		h.u64(r.Gen)
	}
}

// sheet hashes the open sheet.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) sheet(s *SheetStatus) {
	h.flag(s.Open)
	h.text(s.Tab)
	h.text(s.TabName)
	h.text(s.TabTitle)
	h.texts(s.Tabs)
	h.flag(s.Edit)
	h.flag(s.Row != nil)
	if s.Row != nil {
		h.row(s.Row)
	}
}

// row hashes a row's model.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) row(r *RowModel) {
	h.text(r.ID)
	h.text(r.Label)
	h.text(r.Kind)
	h.flag(r.Available)
	h.text(r.Help)
	h.text(r.Section)
	h.text(r.Why)
	switch v := r.Value.(type) {
	case nil:
		h.num(0)
	case int:
		h.num(1)
		h.num(v)
	case float64:
		h.num(2)
		h.flt(v)
	case string:
		h.num(3)
		h.text(v)
	default:
		h.num(4)
		h.text(fmt.Sprint(v))
	}
	h.text(r.Text)
	h.num(len(r.Options))
	for _, o := range r.Options {
		h.num(o.Value)
		h.text(o.Text)
	}
	h.text(r.Unit)
	h.fltp(r.Min)
	h.fltp(r.Max)
	h.fltp(r.Step)
	h.num(len(r.Ladder))
	for _, v := range r.Ladder {
		h.flt(v)
	}
	h.texts(r.Presets)
	h.num(len(r.Actions))
	for _, a := range r.Actions {
		h.text(a.ID)
		h.text(a.Text)
		h.flag(a.Available)
	}
	h.texts(r.Live)
}

// display hashes the display state.
// TRLC-LINKS: REQ-DSO-211
func (h *sig64) display(d *Display) {
	h.flag(d.ShowC1)
	h.flag(d.ShowC2)
	h.num(len(d.ShowCh))
	for _, on := range d.ShowCh {
		h.flag(on)
	}
	h.flag(d.ShowMeas)
	h.texts(d.MeasItems)
	h.num(d.ViewMode)
	h.num(d.MathMode)
	h.num(d.Zoom)
	h.flt(d.ZoomOff)
	h.flag(d.Persist)
	h.text(d.Skin)
	h.text(d.Typeface)
	h.num(d.FFTSrc)
	h.str(d.FFTWindow)
	h.num(d.DecProto)
	h.num(d.DecBaud)
	h.num(d.DecDataBaud)
	h.num(d.DecChA)
	h.num(d.DecChB)
	h.flag(d.DecCPOL)
	h.flag(d.DecCPHA)
	h.flag(d.DecLSB)
	h.text(d.DecParity)
	h.flag(d.DecInverted)
	h.num(d.DecBits)
	h.text(d.DecLayer)
	h.num(d.DecLayerAddr)
	h.num(d.DecLayerDir)
	h.flt(d.DecDelayNs)
	h.num(d.DecFormat)
	h.flag(d.DecDetecting)
	h.flag(d.DecAuto)
	h.text(d.DecNote)
	h.flag(d.DecFound)
	h.flag(d.CurOn)
	h.num(d.CurType)
	h.num(d.CurSel)
	for _, v := range [4][2]float64{d.CurX, d.CurY, d.CurT, d.CurV} {
		h.flt(v[0])
		h.flt(v[1])
	}
	h.num(d.CurVCh)
	h.flag(d.AutosetBusy)
	h.text(d.AutosetMsg)
	h.text(d.Remote)
}
