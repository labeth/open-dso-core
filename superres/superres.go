// Package superres ports the reference-locked stack-and-crunch core from
// internal/web/superres.js to Go for the standalone scope, algorithm-faithful so
// the device and the web CONVERGE to the same stack (see the golden-vector parity
// test). v1 scope: the interp kernel and the reference-locked (SINGLE→UTILITY)
// matching path only — the auto srAlign path, drizzle/cubic kernels, dither and
// model-fit stay web-only (see app/docs/superres-device-plan.md).
//
// Numeric parity (must survive the golden-vector test):
//   - jsRound mirrors JS Math.round (half toward +Inf), not Go's round-half-away.
//   - Inner-product terms are materialized into named float64 locals so Go's FMA
//     on amd64 can't fuse them (V8/ARM don't fuse) — keeps host CI == on-device.
//   - float32 for the reference + drift-normalized frame + mean; float64 for
//     accumulators/scores. Single-threaded, fixed feed order, one accumulator/bin.
//
// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES
package superres

import (
	"math"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// jsRound mirrors JS Math.round (round half UP, toward +Inf): base/shift are
// routinely negative x.5 where Go's math.Round (half away from zero) diverges.
// TRLC-LINKS: REQ-DSO-141
func jsRound(x float64) int { return int(math.Floor(x + 0.5)) }

// TRLC-LINKS: REQ-DSO-141
type chanState struct {
	sum []float64 // a value a fine bin
	cnt []uint32
	// of the bins the noise is read at alone, every statStep-th
	sum2, sumA []float64
	cntA       []uint32
	ref        []float32 // reference for the drift fit
	vpc        float64
	clipSkips  int
}

// TRLC-LINKS: REQ-DSO-141
type template struct {
	data      []float64
	lo, hi, L int
	norm      float64
}

// Stack is one accumulation state: n input samples drizzled onto n*K fine bins.
// TRLC-LINKS: REQ-DSO-141
type Stack struct {
	N, K, Nbins int
	C           [2]chanState
	Align       int // channel alignment/matching runs on
	Frames      int
	Rejected    int
	Clipped     int
	Format      sample.CodeFormat // the samples', for the converter's ends (zero: an 8-bit one's)
	Scores      []float64
	Shifts      []float64
	RefEdgeX    float64
	StatLo      int
	StatHi      int
	SampleS     float64
	UserRef     bool
	MaxShift    int     // translation budget (samples) for the locate; 0 → default 64
	MinMatch    float64 // match-score cut; 0 → default 0.8

	// Reference-lock v2: gated multi-hit sub-sample stacker (see superres.js).
	// The gate [GateLo,GateHi) is the deterministic feature; the grid is GridL·K
	// (not N·K); Hits counts occurrences (one frame yields many on a repetitive
	// signal). SearchR bounds the per-frame search to trigger-predicted ±R (0 =
	// whole frame).
	Gated      bool
	Hits       int
	GateLo     int
	GateHi     int
	GridL      int
	SearchR    int
	AdaptFloor float64 // self-calibrated hit floor (≥ MinMatch): above the
	// reference's own ambient lookalikes, so junk that merely resembles a
	// low-information gate can't stack. 0 = uncalibrated (use MinMatch).
	gtpl *gateTpl
	fed  []float32 // a hit's samples, levelled (Feed)

	// MaxBins is the most fine bins there is memory for (0: any): SeedRefGate
	// refuses a gate that needs more, and TooLong says that it did.
	MaxBins int
	TooLong bool
}

// New is a stack of n input samples, n*k fine bins per channel. Its
// accumulators are made with its gate (gateInstall), for the
// bins of that alone.
// TRLC-LINKS: REQ-DSO-141
func New(n, k int) *Stack {
	c := chanState{vpc: 1.0 / 25}
	return &Stack{
		N: n, K: k, Nbins: n * k,
		C:        [2]chanState{c, c},
		RefEdgeX: -1, StatLo: 0, StatHi: n,
		MaxShift: 64, MinMatch: 0.8,
	}
}

// statBins is the most bins the noise figures are read at.
const statBins = 4096

// statStep is which of nb bins those are, one in so many.
// TRLC-LINKS: REQ-DSO-141
func statStep(nb int) int { return max((nb+statBins-1)/statBins, 1) }

// room makes the accumulators of nb bins, empty: 24 bytes a bin, and 40 for
// each of the statBins.
// TRLC-LINKS: REQ-DSO-141
func (st *Stack) room(nb int) {
	st.Nbins = nb
	ns := (nb + statStep(nb) - 1) / statStep(nb)
	for ch := range st.C {
		C := &st.C[ch]
		C.sum, C.cnt = make([]float64, nb), make([]uint32, nb)
		C.sum2, C.sumA, C.cntA = make([]float64, ns), make([]float64, ns), make([]uint32, ns)
	}
}

// railed reports a channel's codes standing at the end of the converter's
// range (Format): what is past it is not in them.
// TRLC-LINKS: REQ-DSO-141
func (st *Stack) railed(sig []uint8) bool { return measure.ClippedIn(sig, st.Format) }

// median = upper-middle element after sort (matches JS med: s[len>>1]).
// TRLC-LINKS: REQ-DSO-141
func median(a []float64) float64 {
	if len(a) == 0 {
		return 0
	}
	s := append([]float64(nil), a...)
	return selectKth(s, len(s)>>1)
}

// selectKth is the value sorting a would put at index k, found by
// quickselect in place (a is reordered): the element a sort gives, in linear
// time where the sort of a fine grid's sigmas took most of a Result.
// TRLC-LINKS: REQ-DSO-141
func selectKth(a []float64, k int) float64 {
	lo, hi := 0, len(a)-1
	for lo < hi {
		mid := lo + (hi-lo)/2
		if a[mid] < a[lo] {
			a[mid], a[lo] = a[lo], a[mid]
		}
		if a[hi] < a[lo] {
			a[hi], a[lo] = a[lo], a[hi]
		}
		if a[hi] < a[mid] {
			a[hi], a[mid] = a[mid], a[hi]
		}
		p := a[mid]
		i, j := lo, hi
		for i <= j {
			for a[i] < p {
				i++
			}
			for a[j] > p {
				j--
			}
			if i <= j {
				a[i], a[j] = a[j], a[i]
				i++
				j--
			}
		}
		switch {
		case k <= j:
			hi = j
		case k >= i:
			lo = i
		default:
			return a[k]
		}
	}
	return a[k]
}

// Lanes maps the stack's two lanes onto scope channels for a stack aligned
// on channel ch, and names the aligned lane (Stack.Align): C1 and C2 with
// the chosen one aligned, as a two-channel scope stacks; past C2 the chosen
// channel in lane 1 beside C1, so a four-channel scope stacks any channel
// with the same two-lane accumulators.
// TRLC-LINKS: REQ-DSO-141
func Lanes(ch int) (lanes [2]int, align int) {
	if ch < 2 {
		return [2]int{0, 1}, max(ch, 0)
	}
	return [2]int{0, ch}, 1
}

// Other is the scope channel of a stack's second result (Result.Mean2)
// when it aligned on channel ch.
// TRLC-LINKS: REQ-DSO-141
func Other(ch int) int {
	l, a := Lanes(ch)
	return l[1-a]
}
