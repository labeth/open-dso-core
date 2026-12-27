// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"strings"
)

// SENTCfg configures the SENT (SAE J2716) single-wire decode. SENT is a
// pulse-width / tick-encoded protocol measured falling-edge to falling-edge:
// each pulse's period, divided by a nominal "tick", gives a value. A frame opens
// with a 56-tick SYNC/calibration pulse (used to derive the tick), followed by a
// run of nibble pulses (12..27 ticks => value 0..15), optionally closed by a
// variable-length pause pulse.
// TRLC-LINKS: REQ-DSO-018
type SENTCfg struct {
	Inverted   bool    // reverse electrical polarity before finding falling edges
	TickNs     float64 // tick period override in ns (0 => derive tick from the 56-tick SYNC)
	Nibbles    int     // nibble pulses per frame after SYNC (status+data+CRC); 0 => measured, 8 where nothing tells
	PausePulse bool    // a variable pause pulse follows the CRC nibble
	Threshold  float64
	HaveThr    bool
}

const (
	sentSyncTicks = 56.0 // SYNC/calibration pulse width in ticks
	sentNibMin    = 12.0 // shortest nibble pulse (value 0)
	sentNibMax    = 27.0 // longest nibble pulse (value 15)
	sentTol       = 0.20 // ±20% jitter tolerance on the tick
)

// sentHex1 is v's low nibble as one hex digit.
// TRLC-LINKS: REQ-DSO-018
func sentHex1(v int) string { i := v & 0xf; return "0123456789ABCDEF"[i : i+1] }

// sentCRC4Table is the SAE J2716 CRC-4 nibble table (polynomial x^4+x^3+x^2+1).
var sentCRC4Table = [16]int{0, 13, 7, 10, 14, 3, 9, 4, 1, 12, 6, 11, 15, 2, 8, 5}

// sentCRC4 computes the J2716 CRC-4 over the DATA nibbles (seed 5, augmented with
// a final table step). The CRC covers the data nibbles only — not the status
// nibble and not the CRC nibble itself. A frame whose trailing CRC nibble does
// not equal this is flagged, so a corrupted CRC (and random noise, whose CRC is
// essentially never self-consistent) is no longer accepted as a valid frame.
// TRLC-LINKS: REQ-DSO-018
func sentCRC4(data []int) int {
	crc := 5
	for _, d := range data {
		crc = sentCRC4Table[crc] ^ (d & 0xf)
	}
	crc = sentCRC4Table[crc] // augmented final nibble
	return crc & 0xf
}

// sentClampNib clamps v to a nibble's range 0..15.
// TRLC-LINKS: REQ-DSO-018
func sentClampNib(v int) int {
	if v < 0 {
		return 0
	}
	if v > 15 {
		return 15
	}
	return v
}

// sentMaxNibbles are the nibbles of the longest frame: status, six of data and
// the CRC. sentMinNibbles is the shortest: one of data.
const (
	sentMaxNibbles = 8
	sentMinNibbles = 3
)

// sentPauseFirst reports that pulse k, taken for a SYNC with valid nibbles
// among the nib pulses after it, is the pause pulse before one: the next pulse
// is longer than any nibble, or a nibble at a long pause's scale, and has as many
// valid nibbles after it at least; the latter also a CRC that checks.
// TRLC-LINKS: REQ-DSO-018
func sentPauseFirst(period []float64, k, nib, valid int) bool {
	if k+1 >= len(period) || period[k+1] > 2*period[k] {
		return false
	}
	after, tick := 0, period[k+1]/sentSyncTicks
	if period[k+1]/period[k]*sentSyncTicks <= sentNibMax*(1+sentTol) {
		if k+1+nib >= len(period) {
			return false
		}
		data := make([]int, 0, sentMaxNibbles)
		for _, p := range period[k+3 : k+2+nib] {
			data = append(data, sentClampNib(int(math.Round(p/tick))-sentNibMin))
		}
		if last := len(data) - 1; sentCRC4(data[:last]) != data[last] {
			return false
		}
	}
	for j := k + 2; j <= k+1+nib && j < len(period); j++ {
		if r := period[j] / tick; r >= sentNibMin*(1-sentTol) && r <= sentNibMax*(1+sentTol) {
			after++
		}
	}
	return after >= valid
}

// sentNibbles is how many nibbles a frame of the line has (status, one to six
// of data, the CRC): the count at which most of the frames' CRCs check, and
// half of them at least; eight, the usual one, where no count does better.
// TRLC-LINKS: REQ-DSO-018
func sentNibbles(period []float64, first int, tick float64, haveTick bool, isSync func(k int, tick float64) bool) int {
	var good, whole [sentMaxNibbles + 1]int
	for k := first; k < len(period); {
		if !isSync(k, tick) {
			k++
			continue
		}
		if !haveTick {
			tick = period[k] / sentSyncTicks
		}
		k++
		// the CRC over the data nibbles so far: the status nibble is none
		crc := 5
		for n := 1; n <= sentMaxNibbles && k < len(period); n++ {
			v := int(math.Round(period[k]/tick)) - 12
			if v < 0 || v > 15 {
				break
			}
			if n >= sentMinNibbles {
				whole[n]++
				if sentCRC4Table[crc]&0xf == v {
					good[n]++
				}
			}
			if n > 1 {
				crc = sentCRC4Table[crc] ^ v
			}
			k++
		}
	}
	best := sentMaxNibbles
	for n := sentMaxNibbles - 1; n >= sentMinNibbles; n-- {
		if good[n] > good[best] && 2*good[n] >= whole[n] {
			best = n
		}
	}
	return best
}

// SENT decodes a SENT (SAE J2716) signal from one channel's sampled codes.
// It slices to logic, treats every falling edge as a pulse-period boundary, finds
// the 56-tick SYNC (or uses cfg.TickNs), then reads each following pulse as a
// nibble value = round(width/tick) - 12. Emits a "sync" span, one "data" span per
// nibble, a "crc" span for the last nibble of the frame, and (when cfg.PausePulse)
// a "pause" span for the trailing pause pulse. Robust to jitter and hostile input.
// TRLC-LINKS: REQ-DSO-018
func SENT(codes []uint8, colTimeS float64, cfg SENTCfg) Result { //nolint:gocyclo // a protocol state machine kept step for step with its decode_*.js twin (parity tests)
	nib := cfg.Nibbles
	if nib <= 0 {
		nib = sentMaxNibbles // status + 6 data + CRC (the typical fast-channel frame)
	}
	if nib > 64 { // bound the per-frame inner loop against a hostile config
		nib = 64
	}
	S := sliceChannel(codes, cfg.Threshold, cfg.HaveThr)
	if !S.ok {
		return Result{Proto: protoSENT, Error: S.reason}
	}
	n := S.n

	// Falling edges (high->low) mark the start of each pulse period. Use the
	// interpolated crossing x for sub-sample period precision; the integer index
	// i anchors the span.
	var fallX []float64
	var fallI []int
	for _, e := range S.edges {
		if ((e.dir < 0 && !cfg.Inverted) || (e.dir > 0 && cfg.Inverted)) && e.i < n {
			fallX = append(fallX, e.x)
			fallI = append(fallI, e.i)
		}
	}
	if len(fallX) < 2 {
		return Result{Proto: protoSENT, Error: "no SENT pulses (need >= 2 falling edges)"}
	}

	// One pulse period per consecutive pair of falling edges.
	np := len(fallX) - 1
	period := make([]float64, np)
	for k := range np {
		period[k] = fallX[k+1] - fallX[k]
	}

	haveTick := cfg.TickNs > 0 && colTimeS > 0
	var seedTick float64 // samples per tick
	if haveTick {
		seedTick = (cfg.TickNs * 1e-9) / colTimeS
	}

	// Locate the first SYNC (~56 ticks). With an explicit tick, a SYNC is any
	// pulse within ±20% of 56*tick. Otherwise hypothesize each pulse as the SYNC
	// (tick = width/56) and accept the first whose following pulses validate as
	// nibbles (12..27 ticks) — a real SYNC is followed by valid nibbles; a nibble
	// mis-taken as SYNC yields a tiny tick that blows every follower out of range.
	firstSync := -1
	if haveTick { //nolint:nestif // a protocol state machine kept step for step with its decode_*.js twin (parity tests)
		for k := range np {
			if sync := func(k int) bool { return math.Abs(period[k]/seedTick-sentSyncTicks) <= sentTol*sentSyncTicks }; sync(k) && (k+1 >= np || !sync(k+1)) {
				firstSync = k
				break
			}
		}
	} else {
		for k := range np {
			if period[k] <= 0 {
				continue
			}
			tickHyp := period[k] / sentSyncTicks
			if tickHyp <= 0 {
				continue
			}
			valid, checked := 0, 0
			for j := 1; j <= nib && k+j < np; j++ {
				checked++
				r := period[k+j] / tickHyp
				if r >= sentNibMin*(1-sentTol) && r <= sentNibMax*(1+sentTol) {
					valid++
				}
			}
			if sentPauseFirst(period, k, nib, valid) {
				continue // the pause pulse before the SYNC
			}
			if checked > 0 && float64(valid) >= math.Ceil(0.6*float64(checked)) {
				firstSync = k
				seedTick = tickHyp
				break
			}
		}
		// Fallback for a short capture that never validated a run: take the
		// longest pulse as the SYNC. Keeps a single-frame capture decodable and
		// never panics on garbage (bounded, best-effort).
		if firstSync < 0 {
			maxK, maxV := -1, 0.0
			for k := range np {
				if period[k] > maxV {
					maxV, maxK = period[k], k
				}
			}
			if maxK >= 0 && maxV > 0 {
				firstSync = maxK
				seedTick = maxV / sentSyncTicks
			}
		}
	}
	if firstSync < 0 || seedTick <= 0 {
		return Result{Proto: protoSENT, Error: "no SENT SYNC (~56-tick) pulse found"}
	}

	looksSync := func(P, tick float64) bool {
		return tick > 0 && math.Abs(P/tick-sentSyncTicks) <= sentTol*sentSyncTicks
	}
	// a pause pulse may last as long as a SYNC (12 to 768 ticks): of two in a
	// row the second is the SYNC, as no nibble is near one
	isSync := func(k int, tick float64) bool {
		return looksSync(period[k], tick) && (k+1 >= np || !looksSync(period[k+1], tick))
	}
	if cfg.Nibbles <= 0 {
		nib = sentNibbles(period, firstSync, seedTick, haveTick, isSync)
	}

	var spans []Span
	var bytes []int
	var toks []string
	goodCRC := false // at least one frame whose CRC-4 checks out
	curTick := seedTick
	k := firstSync
	guard, maxIter := 0, np+4 // paranoia: k strictly advances, so this never trips
	for k < np {
		if guard++; guard > maxIter {
			break
		}
		// Expect a SYNC here; if this pulse isn't one, hunt forward for the next.
		if !isSync(k, curTick) {
			k++
			continue
		}
		spans = append(spans, Span{fallI[k], fallI[k+1], "SYNC", "sync", 0})
		toks = append(toks, "SYNC")
		if !haveTick {
			curTick = period[k] / sentSyncTicks // recalibrate the tick every frame
		}
		k++

		// Decode up to `nib` nibble pulses. Collect the frame's nibbles so the
		// trailing CRC nibble can be VERIFIED (J2716 CRC-4 over the data nibbles) —
		// a bad CRC is flagged, not silently accepted.
		frameNibs := make([]int, 0, nib)
		for nbIdx := 0; nbIdx < nib && k < np; nbIdx++ {
			P := period[k]
			if looksSync(P, curTick) { // a SYNC mid-frame => frame truncated; re-handle it
				break
			}
			val := int(math.Round(P/curTick)) - 12
			if val < 0 || val > 15 { // out-of-range pulse: a coding error, not a nibble
				cv := sentClampNib(val)
				spans = append(spans, Span{fallI[k], fallI[k+1], "!" + sentHex1(cv), kindFrameError, cv})
				toks = append(toks, "!"+sentHex1(cv))
				frameNibs = append(frameNibs, cv)
				k++
				continue
			}
			frameNibs = append(frameNibs, val)
			if nbIdx == nib-1 { // CRC nibble: verify over the data nibbles [1 .. len-2]
				n := len(frameNibs)
				data := frameNibs[:0] // status-only / crc-only frames => CRC over no data
				if n >= 2 {
					data = frameNibs[1 : n-1]
				}
				valid := sentCRC4(data) == val
				kind, txt := "crc", sentHex1(val)
				if !valid {
					kind, txt = kindFrameError, "!"+sentHex1(val)
				} else {
					goodCRC = true
				}
				spans = append(spans, Span{fallI[k], fallI[k+1], txt, kind, val})
				toks = append(toks, txt)
				bytes = append(bytes, val)
			} else {
				spans = append(spans, Span{fallI[k], fallI[k+1], sentHex1(val), kindData, val})
				toks = append(toks, sentHex1(val))
				bytes = append(bytes, val)
			}
			k++
		}

		// Optional trailing pause pulse (variable length, not a nibble).
		if cfg.PausePulse && k < np && !looksSync(period[k], curTick) {
			spans = append(spans, Span{fallI[k], fallI[k+1], "PAUSE", "pause", 0})
			toks = append(toks, "PAUSE")
			k++
		}
	}
	if len(spans) == 0 {
		return Result{Proto: protoSENT, Error: "no SENT SYNC (~56-tick) pulse found"}
	}
	// OK means a genuinely valid frame was decoded — at least one with a good
	// CRC-4. Noise and corrupted frames still return their spans (so the display
	// can show them with the CRC flagged), but OK=false so nothing downstream (the
	// serial trigger, callers) treats garbage as a confirmed SENT frame.
	res := Result{
		OK: goodCRC, Proto: protoSENT, Spans: spans, Text: strings.Join(toks, " "),
		Bytes: bytes, SPB: curTick, Thr: S.threshold,
	}
	if !goodCRC {
		res.Error = "no CRC-valid SENT frame"
	}
	return res
}
