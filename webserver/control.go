// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"

	"github.com/labeth/open-dso-core/webserver/shape"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// PerChannel is the controls that take a channel.
var PerChannel = map[string]bool{
	"vdiv": true, "offset": true, "probe": true, "coupling": true, "bwlimit": true, "invert": true, "on": true,
}

// hSet applies one scalar control: {"control":name,"value":v}, with "ch" the
// channel of a per-channel one, and the qualifiers' parameters. The reply is {"ok","applied","err"}.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hSet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	req := Control{Ch: -1}
	// 4 KB cap: a scalar-verb body is tens of bytes; an unbounded decoder
	// would buffer an attacker-sized body on a 64 MB-class ARM.
	if err := DecodeSmall(r.Body, &req); err != nil {
		WriteBadJSON(w)
		return
	}
	if req.ValueV != nil {
		req.Value, req.ValueV = *req.ValueV, nil
	}
	for _, v := range []float64{req.Value, req.Lvl, req.Lo, req.Hi, req.Min, req.Max} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			WriteJSON(w, map[string]any{"ok": false, "err": "bad value"})
			return
		}
	}
	a := s.sc.Settings().Set(r.Context(), req)
	out := map[string]any{"ok": a.OK}
	if a.Value != nil {
		out["applied"] = a.Value
	}
	if !a.Brief {
		out["err"] = a.Err
	}
	WriteJSON(w, out)
}

// hZones installs the zone-trigger rectangles (POST JSON array of zones in
// edge-anchored seconds x display codes, or x volts at the probe tip: v_lo,
// v_hi). Empty array clears.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hZones(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	tr, ok := s.sc.Triggers()
	if !ok {
		http.Error(w, "no zone trigger", http.StatusNotFound)
		return
	}
	var zs []struct {
		DtLoS  float64  `json:"dt_lo_s"`
		DtHiS  float64  `json:"dt_hi_s"`
		CodeLo int      `json:"code_lo"`
		CodeHi int      `json:"code_hi"`
		VLo    *float64 `json:"v_lo"` // volts at the probe tip
		VHi    *float64 `json:"v_hi"`
		Avoid  bool     `json:"avoid"`
		Ch     int      `json:"ch"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&zs); err != nil {
		WriteBadJSON(w)
		return
	}
	if len(zs) > 4 {
		zs = zs[:4]
	}
	if len(zs) > 0 && zs[0].VLo != nil {
		zv, ok := tr.(ZonesVolts)
		if !ok {
			WriteJSON(w, map[string]any{"ok": false, "err": "this scope's zone trigger takes display codes (code_lo, code_hi)"})
			return
		}
		out := make([]wire.ZoneV, 0, len(zs))
		for _, z := range zs {
			if z.VLo == nil || z.VHi == nil || !finite(z.DtLoS, z.DtHiS, *z.VLo, *z.VHi) {
				WriteJSON(w, map[string]any{"ok": false, "err": "a zone needs dt_lo_s, dt_hi_s, v_lo and v_hi, all numbers"})
				return
			}
			out = append(out, wire.ZoneV{DtLoS: z.DtLoS, DtHiS: z.DtHiS, VLo: *z.VLo, VHi: *z.VHi, Avoid: z.Avoid, Ch: z.Ch})
		}
		n, err := zv.SetZonesV(out)
		if err != nil {
			WriteJSON(w, map[string]any{"ok": false, "err": err.Error()})
			return
		}
		WriteJSON(w, map[string]any{"ok": true, "zones": n})
		return
	}
	out := make([]wire.Zone, 0, len(zs))
	for _, z := range zs {
		if math.IsNaN(z.DtLoS) || math.IsNaN(z.DtHiS) || math.IsInf(z.DtLoS, 0) || math.IsInf(z.DtHiS, 0) {
			continue
		}
		out = append(out, wire.Zone{
			DtLoS: z.DtLoS, DtHiS: z.DtHiS,
			CodeLo: clampI(z.CodeLo, 0, 255), CodeHi: clampI(z.CodeHi, 0, 255),
			Avoid: z.Avoid, Ch: z.Ch & 1,
		})
	}
	tr.SetZones(out)
	WriteJSON(w, map[string]any{"ok": true, "zones": len(out)})
}

// hSerial installs the serial/protocol-trigger configuration (POST, the
// scope's configuration as JSON); arm and disarm are separate, via
// /api/set {control:"serialmode"}. GET answers the trigger as armed (on
// the display, a phone or a page): a page shows it rather than replace it
// with its own empty match.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hSerial(w http.ResponseWriter, r *http.Request) {
	tr, ok := s.sc.Triggers()
	if r.Method == http.MethodGet {
		cfg, mode, readable := any(nil), 0, false
		if ok {
			cfg, mode, readable = tr.SerialConfig()
		}
		if !readable {
			WriteJSON(w, map[string]any{"ok": false, "err": "no serial trigger"})
			return
		}
		WriteJSON(w, map[string]any{"ok": true, "params": cfg, "mode": mode})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
		return
	}
	if !ok {
		http.Error(w, "no serial trigger", http.StatusNotFound)
		return
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<16))
	if err := tr.SetSerial(dec.Decode); err != nil {
		if r, refused := errors.AsType[RefusedError](err); refused {
			WriteJSON(w, map[string]any{"ok": false, "err": r.Error()})
			return
		}
		WriteBadJSON(w)
		return
	}
	WriteJSON(w, map[string]any{"ok": true})
}

// hSerialProtocols lists the protocols the trigger takes.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hSerialProtocols(w http.ResponseWriter, _ *http.Request) {
	tr, ok := s.sc.Triggers()
	if !ok {
		http.Error(w, "no serial trigger", http.StatusNotFound)
		return
	}
	WriteJSON(w, tr.SerialProtocols())
}

// finite reports whether every value is a number.
// TRLC-LINKS: REQ-DSO-162
func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// TRLC-LINKS: REQ-DSO-162
func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// errMaskChannel refuses a mask beyond the two channels a scope has that does not
// say how many it has.
var errMaskChannel = errors.New("mask test: this scope has C1 and C2")

// hMask uploads the envelope mask (POST JSON {lo_b64,hi_b64,win,ch}, a byte
// a column in base64; win 0 clears).
// The envelopes are display-window columns (win = the scope's window
// columns at build time); the client builds and dilates.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hMask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	mk, ok := s.sc.Masks()
	if !ok {
		http.Error(w, "no mask test", http.StatusNotFound)
		return
	}
	var m struct {
		Lo         []uint8  `json:"lo_b64"`
		Hi         []uint8  `json:"hi_b64"`
		Win        int      `json:"win"`
		Ch         int      `json:"ch"`
		TdivS      float64  `json:"tdiv_s"`
		SampleS    float64  `json:"sample_s"`
		PeakDetect bool     `json:"peak_detect"`
		PosFrac    *float64 `json:"pos_frac"` // the trigger's place across the window at build time
		IfGen      *uint64  `json:"if_gen"`   // a re-install: the install it replaces (the status's mask_gen)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&m); err != nil {
		WriteBadJSON(w)
		return
	}
	if m.Win == 0 && len(m.Lo) == 0 && len(m.Hi) == 0 {
		mk.ClearMask()
		WriteJSON(w, map[string]any{"ok": true, "cleared": true, "gen": mk.MaskGen()})
		return
	}
	if len(m.Lo) != m.Win || len(m.Hi) != m.Win || m.Win <= 0 || m.Win > 1<<20 {
		WriteJSON(w, map[string]any{"ok": false, "err": "length mismatch"})
		return
	}
	err := errMaskChannel // of two
	if mc, ok := mk.(MaskChannels); ok {
		err = mc.MaskChannel(m.Ch)
	} else if m.Ch == 0 || m.Ch == 1 {
		err = nil
	}
	if err != nil { // never another channel in its place
		WriteJSON(w, map[string]any{"ok": false, "err": err.Error()})
		return
	}
	// a page re-scaling its mask to a new V/div names the install it replaces:
	// refused once the scope's mask changed since (cleared or replaced on the
	// display, by a phone or another page), so a cleared mask does not come back
	if m.IfGen != nil {
		if cur := mk.MaskGen(); cur != *m.IfGen {
			WriteJSON(w, map[string]any{"ok": false, "stale": true, "gen": cur, "err": "the scope's mask changed since this page installed it"})
			return
		}
	}
	mk.SetMask(wire.Mask{Lo: m.Lo, Hi: m.Hi, WinCols: m.Win, Ch: m.Ch, TdivS: m.TdivS, SampleS: m.SampleS, PeakDetect: m.PeakDetect, PosFrac: m.PosFrac})
	// gen names this install: the page keeps re-scaling its mask only while
	// the scope still holds it (the status's mask_gen)
	WriteJSON(w, map[string]any{"ok": true, "win": m.Win, "gen": mk.MaskGen()})
}

// hBode serves the accumulated Frequency-Response (Bode) curve as parallel
// arrays (compact for the plot): frequency (Hz), magnitude (dB), phase (deg),
// sorted ascending by frequency.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hBode(w http.ResponseWriter, _ *http.Request) {
	bd, ok := s.sc.Bode()
	if !ok {
		http.Error(w, "no Bode", http.StatusNotFound)
		return
	}
	pts := bd.BodePoints()
	f := make([]float64, len(pts))
	g := make([]float64, len(pts))
	p := make([]float64, len(pts))
	for i, pt := range pts {
		f[i], g[i], p[i] = pt.FreqHz, pt.GainDB, pt.PhaseDeg
	}
	WriteJSON(w, map[string]any{"ok": true, "n": len(pts), "freq": f, "gain_db": g, "phase_deg": p})
}

// hMaskFail serves one captured failing frame from the ring as JSON (gallery
// click — not a hot path). ?i=k indexes the snapshot, most recent last.
// TRLC-LINKS: REQ-DSO-162
func (s *Server) hMaskFail(w http.ResponseWriter, r *http.Request) {
	mk, ok := s.sc.Masks()
	if !ok {
		http.Error(w, "no mask test", http.StatusNotFound)
		return
	}
	ring := mk.MaskFails()
	i := 0
	_, _ = fmt.Sscanf(r.URL.Query().Get("i"), "%d", &i) // bad: 0, the newest
	if i < 0 || i >= len(ring) {
		WriteJSON(w, map[string]any{"ok": false, "err": "no such failure", "count": len(ring)})
		return
	}
	f := ring[i]
	// Current calibrated vertical scales, so the replay view reads real volts.
	// The ring stores raw codes only, so these are the scales NOW — exact
	// unless V/div, offset, or probe changed since the failure was captured,
	// and far better than a hard-coded 1 V/div ×1 (CSV/sigrok exports were
	// wrong off that scale).
	off, vpc := mk.VertScales()
	WriteJSON(w, map[string]any{
		"ok": true, "i": i, "count": len(ring),
		"seq": f.Seq, "at_ms": f.AtNs / 1e6,
		"fail_col": f.FailCol, "fail_code": f.FailCode, "fail_sample": f.FailSample,
		"edge_x": f.EdgeX, "sample_s": f.SampleS, "valid": f.Valid, "win_cols": f.WinCols,
		"vpc1": vpc[0], "vpc2": vpc[1], "off1_v": off[0], "off2_v": off[1],
		"c1": shape.RawInt16(f.C1), "c2": shape.RawInt16(f.C2),
	})
}
