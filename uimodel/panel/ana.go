// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
)

// The workspace tools use the shared analysis package (packets, eye and
// jitter, spectral peaks, statistics, reference difference, repeats)
// through this file only, so its API is bound in one place.

// Packet is a decoded message.
type Packet = analysis.Packet

// PacketList is the packet list of the capture on screen, as the decode lane has it.
type PacketList = analysis.PacketList

// Eye accumulates an eye diagram.
type Eye = analysis.Eye

// EyeResult is an eye's figures and density grid.
type EyeResult = analysis.EyeResult

// EyeBox is an eye opening.
type EyeBox = analysis.EyeBox

// Peak is a spectral line.
type Peak = analysis.Peak

// THD is a peak list's harmonic distortion.
type THD = analysis.THD

// Stats is a running statistic.
type Stats = analysis.Stats

// The eye grid's code window: the graticule's 8 divisions.
const (
	eyeCodeHi = analysis.EyeCodeHi
	eyeCodeLo = analysis.EyeCodeLo
)

// anaPackets groups a decode into packets.
// TRLC-LINKS: REQ-DSO-214
func anaPackets(r decode.Result, recordLen int) []Packet { return analysis.Packets(r, recordLen) }

// anaNewEye returns an empty eye.
// TRLC-LINKS: REQ-DSO-215
func anaNewEye(cols, rows int) *Eye { return analysis.NewEye(cols, rows) }

// anaPeaks finds the strongest lines of a spectrum taken with window w, in
// frequency order.
// TRLC-LINKS: REQ-DSO-216
func anaPeaks(db []float64, binHz float64, n int, w framecalc.Window) []Peak {
	return analysis.WindowPeaks(db, binHz, n, w)
}

// anaHarmonics numbers the harmonics of f0 (0: the largest peak) in place
// and returns the THD.
// TRLC-LINKS: REQ-DSO-216
func anaHarmonics(ps []Peak, f0 float64) THD { return analysis.Harmonics(ps, f0) }

// anaRefDiff compares a live trace with a reference (divisions).
// TRLC-LINKS: REQ-DSO-218
func anaRefDiff(live, ref []float64, tolDiv float64) (maxAbs, rms, pct float64) {
	return analysis.RefDiff(live, ref, tolDiv)
}
