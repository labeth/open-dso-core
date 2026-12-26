// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// CANFDCfg configures the CAN / CAN-FD decoder.
//
// The input is a single, already single-ended logic line (e.g. CAN_H-CAN_L
// through a transceiver, or a pre-sliced probe). We map the sliced logic level
// to the CAN bus state: dominant = logic 0, recessive = logic 1. The bus rests
// recessive, which is the high level; Inverted, the low one (CAN_L alone, or a
// transceiver's inverted output).
// TRLC-LINKS: REQ-DSO-018
type CANFDCfg struct {
	NominalBaud int // arbitration-phase bit rate; 0 => auto-infer from the shortest bit run
	// DataBaud is the bit rate a CAN FD frame with its BRS bit set switches
	// to; 0 finds it among the usual rates by the frame's CRC (canDataBauds).
	DataBaud  int
	Inverted  bool    // the line rests low: dominant is the high level
	Threshold float64 // slice threshold override
	HaveThr   bool    // honour Threshold instead of the auto midpoint
}

// canCRC15 is the classic-CAN CRC-15 (generator polynomial 0x4599, i.e.
// x^15+x^14+x^10+x^8+x^7+x^4+x^3+1) over the destuffed bit stream from SOF
// through the end of the data field. Register seeded 0, MSB-first.
// TRLC-LINKS: REQ-DSO-018
func canCRC15(bits []int) int {
	crc := 0
	for _, b := range bits {
		next := ((crc >> 14) & 1) ^ (b & 1)
		crc = (crc << 1) & 0x7fff
		if next != 0 {
			crc ^= 0x4599
		}
	}
	return crc & 0x7fff
}

// fdDataLen maps a CAN-FD DLC (0..15) to a byte count (classic 0..8, then the
// FD steps 12/16/20/24/32/48/64).
// TRLC-LINKS: REQ-DSO-018
func fdDataLen(dlc int) int {
	switch {
	case dlc <= 8:
		return dlc
	case dlc == 9:
		return 12
	case dlc == 10:
		return 16
	case dlc == 11:
		return 20
	case dlc == 12:
		return 24
	case dlc == 13:
		return 32
	case dlc == 14:
		return 48
	default:
		return 64
	}
}

// canReader pulls destuffed CAN bits (0=dominant, 1=recessive) from a sliced
// channel. It samples at the middle of each bit cell, advancing pos by spb, and
// removes stuff bits (after 5 identical bits the next wire bit is a stuff bit)
// while stuffOn is set. bits records the destuffed stream while record is set
// (used for the CRC-15 check). All reads are bounds-checked; out of range => ok
// false and the caller aborts the frame.
// TRLC-LINKS: REQ-DSO-018
type canReader struct {
	S        sliced
	inverted bool
	pos      float64
	spb      float64
	runVal   int
	runLen   int
	stuffOn  bool
	record   bool
	stuffed  int
	stuffErr bool // a stuff bit was NOT the opposite of its 5-run (6 same = violation)
	bits     []int
	wire     []int // the bits as sent while record is set, stuff bits among them (CAN FD's CRC)
	li0, li1 int   // sample span of the last raw bit read
	ei       int   // next edge to consider for resynchronization
}

// canResync re-synchronizes the bit clock as a CAN controller does: an edge
// within 0.4 bit of the expected boundary becomes the boundary. Free-running
// from SOF, a 2 % bit-time error (edges quantized to 2-sample steps on a live
// envelope, 8 samples a bit) slips bits by mid-frame (ID 123 55 AA 0F F0
// reads 45 D4 1F E1 at 100 us/div).
// TRLC-LINKS: REQ-DSO-018
func (r *canReader) resync() {
	w := 0.4 * r.spb
	for r.ei < len(r.S.edges) && r.S.edges[r.ei].x < r.pos-w {
		r.ei++
	}
	if r.ei < len(r.S.edges) && math.Abs(r.S.edges[r.ei].x-r.pos) <= w {
		r.pos = r.S.edges[r.ei].x
	}
}

// readRaw samples one wire bit at pos+0.5*spb and advances pos by spb.
// TRLC-LINKS: REQ-DSO-018
func (r *canReader) readRaw() (int, bool) {
	r.resync()
	center := r.pos + 0.5*r.spb
	r.li0 = int(math.Round(r.pos))
	end := int(math.Round(r.pos+r.spb)) - 1
	if end >= r.S.n {
		end = r.S.n - 1
	}
	if end < r.li0 {
		end = r.li0
	}
	r.li1 = end
	r.pos += r.spb
	lvl := logicAt(&r.S, center)
	if lvl < 0 {
		return -1, false
	}
	if r.inverted {
		return 1 - lvl, true // high = dominant
	}
	return lvl, true // low(0) = dominant(0)
}

// next returns the next destuffed CAN bit, consuming a preceding stuff bit when
// the running same-bit count has reached 5.
// TRLC-LINKS: REQ-DSO-018
func (r *canReader) next() (int, bool) {
	if r.stuffOn && r.runLen >= 5 {
		sv, ok := r.readRaw()
		if !ok {
			return -1, false
		}
		r.stuffed++
		if r.record {
			r.wire = append(r.wire, sv)
		}
		if sv == r.runVal { // 6 consecutive identical bits => bit-stuff violation
			r.stuffErr = true // (e.g. an all-dominant / aliased-constant "bus" is not a legal frame)
		}
		r.runVal, r.runLen = sv, 1
	}
	v, ok := r.readRaw()
	if !ok {
		return -1, false
	}
	if v == r.runVal {
		r.runLen++
	} else {
		r.runVal, r.runLen = v, 1
	}
	if r.record {
		r.bits = append(r.bits, v)
		r.wire = append(r.wire, v)
	}
	return v, true
}

// readField reads nbits destuffed bits MSB-first into an int and reports the
// sample span [i0,i1] covered (first bit start .. last bit end).
// TRLC-LINKS: REQ-DSO-018
func (r *canReader) readField(nbits int) (val, i0, i1 int, ok bool) {
	i0, i1 = -1, -1
	for k := range nbits {
		b, o := r.next()
		if !o {
			return 0, i0, i1, false
		}
		if k == 0 {
			i0 = r.li0
		}
		i1 = r.li1
		val = (val << 1) | b
	}
	return val, i0, i1, true
}

// TRLC-LINKS: REQ-DSO-018
type canFrame struct {
	spans []Span
	toks  []string
	bytes []int
	endI  int
	ok    bool
	crcOK bool // the frame's CRC checks, without a stuffing violation
	// dataSpb is the samples a bit its data phase was read at where its BRS
	// bit switched the rate, 0 where none was found (noRate) or it did not.
	dataSpb float64
	noRate  bool // the rate switched, to none the frame's CRC checks at
}

// canDataBauds are the data-phase rates a CAN FD bus may switch to, the
// usual ones first: where none is given, a frame is read at each until its
// stuff count, fixed stuff bits and CRC all check.
var canDataBauds = []int{2e6, 5e6, 4e6, 8e6, 1e6, 500e3, 2.5e6, 3e6, 1.5e6, 800e3, 6666667, 10e6}

// CANDataBauds are the data-phase rates a CAN FD bus may be set to, rising.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func CANDataBauds() []int { return slices.Sorted(slices.Values(canDataBauds)) }

// canNoRateText is what stands for the data phase of a CAN FD frame whose
// bit rate switched to one that is not known.
const canNoRateText = "DATA RATE?"

// canNoRateFrames is how many frames in a row may find no data rate before
// the decode stops trying the usual ones on every frame.
const canNoRateFrames = 8

// canRateText is a bit rate as the decode writes it: 2M, 500k, 6.67M.
// TRLC-LINKS: REQ-DSO-018
func canRateText(baud float64) string {
	unit, v := "", baud
	switch {
	case baud >= 999.5e3:
		unit, v = "M", baud/1e6
	case baud >= 1e3:
		unit, v = "k", baud/1e3
	}
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) + unit
}

// CANFD decodes classic CAN and CAN-FD frames, 11- and 29-bit identifiers (ID,
// control, DLC, data with dynamic destuffing, the stuff count and CRC-17/21:
// canFDTrailer) on one sliced logic line. A frame whose BRS bit switches the
// bit rate is read at cfg.DataBaud, or at the usual rate its CRC checks at,
// which Result.DataBaud and the text ("BRS 2M") tell; where none does, the
// frame ends in a "DATA RATE?" mark and no bytes are made up for it.
// TRLC-LINKS: REQ-DSO-018
func CANFD(codes []uint8, colTimeS float64, cfg CANFDCfg) Result {
	S := sliceChannel(codes, cfg.Threshold, cfg.HaveThr)
	if !S.ok {
		return Result{Proto: protoCANFD, Error: S.reason}
	}

	if cfg.NominalBaud <= 0 {
		return canAutoRate(S, colTimeS, cfg)
	}
	if colTimeS <= 0 {
		return Result{Proto: protoCANFD, Error: "invalid colTimeS for explicit baud"}
	}
	r, _ := canDecodeAt(S, colTimeS, cfg, (1.0/float64(cfg.NominalBaud))/colTimeS)
	return r
}

// canAutoRate decodes at the nominal rate the edges tell. In a frame whose
// BRS bit switches the rate most bits are the data phase's, and the edges tell
// that rate instead: when no frame checks at it, the standard nominal rates
// below it are read, and one stands where such a frame's CRC checks.
// TRLC-LINKS: REQ-DSO-018
func canAutoRate(sl sliced, colTimeS float64, cfg CANFDCfg) Result {
	s, reason := inferCANspb(sl)
	res := Result{Proto: protoCANFD, Error: reason}
	good := false
	if reason == "" {
		res, good = canDecodeAt(sl, colTimeS, cfg, snapCANBaud(s, colTimeS))
	}
	if good || !(colTimeS > 0) {
		return res
	}
	for _, baud := range slices.Backward(canStandardBauds) {
		spb := 1 / (baud * colTimeS)
		if !(spb >= 3) || reason == "" && spb < 1.02*s || !canSwitchedFrame(sl, cfg, spb) {
			continue
		}
		if r, ok := canDecodeAt(sl, colTimeS, cfg, spb); ok && r.DataBaud > 0 {
			return r
		}
	}
	return res
}

// canSwitchedFrame reports whether one of the record's first frames, read at
// spb samples a bit, is a CAN FD one whose BRS bit is set.
// TRLC-LINKS: REQ-DSO-018
func canSwitchedFrame(sl sliced, cfg CANFDCfg, spb float64) bool {
	seen := 0
	for k, e := range sl.edges {
		if e.dir != cfg.sofDir() || !canIdleBefore(sl, k, spb) {
			continue
		}
		if h := readCANHeader(sl, cfg, e.x, spb); h.ok && h.fd && h.brs {
			return true
		}
		if seen++; seen >= 16 {
			break
		}
	}
	return false
}

// sofDir is the direction of the edge that opens a frame: the first dominant
// bit after the idle, falling unless the line rests low.
// TRLC-LINKS: REQ-DSO-018
func (c CANFDCfg) sofDir() int {
	if c.Inverted {
		return 1
	}
	return -1
}

// canDecodeAt decodes the record's frames at spb samples a nominal bit, and
// reports whether one's CRC checked.
// TRLC-LINKS: REQ-DSO-018
func canDecodeAt(sl sliced, colTimeS float64, cfg CANFDCfg, spb float64) (Result, bool) {
	if !(spb >= 3) {
		return Result{Proto: protoCANFD, Error: fmt.Sprintf("%.1f samples/bit; need >= 3", spb)}, false
	}
	// the data-phase rates to read a switched frame at: the one given, or the
	// usual ones, as samples a bit
	var rates []float64
	if colTimeS > 0 {
		if cfg.DataBaud > 0 {
			rates = canSpbs(rates, spb, colTimeS, cfg.DataBaud)
		} else {
			rates = canSpbs(rates, spb, colTimeS, canDataBauds...)
		}
	}
	given := cfg.DataBaud > 0

	var spans []Span
	var toks []string
	var allBytes []int
	frames, unread, good := 0, 0, false
	found := 0.0 // the data phase's samples a bit, once a frame checked at it
	nextAllowed := 0
	for k := 0; k < len(sl.edges); k++ {
		e := sl.edges[k]
		if e.dir != cfg.sofDir() || e.i < nextAllowed {
			continue
		}
		idle := canIdleBefore(sl, k, spb)
		if !idle && k > 0 {
			continue
		}
		if frames >= canMostFrames { // bounded: never spin on a hostile capture
			txt := fmt.Sprintf("NOT READ past %d frames", canMostFrames)
			spans = append(spans, Span{e.i, sl.n - 1, txt, "gap", 0})
			toks = append(toks, txt)
			break
		}
		try := rates
		if !given && found == 0 && unread >= canNoRateFrames {
			try = nil
		}
		fr := decodeCANOneFrame(sl, cfg, e.x, spb, try, given || found > 0)
		if !fr.ok || !idle && !fr.crcOK {
			continue
		}
		if fr.crcOK && fr.dataSpb > 0 && found == 0 {
			found = fr.dataSpb
			if rates = []float64{found}; unread > 0 { // the frames before it, read again at its rate
				spans, toks, allBytes = nil, nil, nil
				frames, unread, good, nextAllowed, k = 0, 0, false, 0, -1
				continue
			}
		}
		if fr.noRate {
			unread++
		}
		good = good || fr.crcOK
		frames++
		spans = append(spans, fr.spans...)
		if fr.dataSpb > 0 { // "FD" is told before what follows the switch
			fr.toks = slices.Insert(fr.toks, slices.Index(fr.toks, "FD")+1, "BRS "+canRateText(1/(fr.dataSpb*colTimeS)))
		}
		toks = append(toks, fr.toks...)
		allBytes = append(allBytes, fr.bytes...)
		nextAllowed = fr.endI + 1
	}
	if frames == 0 {
		return Result{Proto: protoCANFD, Error: "no CAN frame found"}, false
	}
	// The nominal rate it decoded at: BUS's lock keeps it, so the bus is
	// decoded at it afterwards (without it the panel keeps its 115200 default
	// and decodes a 500 kbit/s bus at that).
	baud, dataBaud := cfg.NominalBaud, 0
	if baud <= 0 && colTimeS > 0 {
		baud = int(math.Round(1 / (spb * colTimeS)))
	}
	if found > 0 {
		dataBaud = int(math.Round(1 / (found * colTimeS)))
	}
	return Result{
		OK: true, Proto: protoCANFD, Spans: spans, Text: strings.Join(toks, " "),
		Bytes: allBytes, Baud: baud, DataBaud: dataBaud, SPB: spb, Thr: sl.threshold, Inverted: cfg.Inverted,
	}, good
}

// canMostFrames is the most frames one record's decode reads; what follows is
// said to be left out.
const canMostFrames = 4096

// canSpbs appends the samples a bit of the rates a record can show (three
// samples a bit or more) that are no slower than the nominal one, spb.
// TRLC-LINKS: REQ-DSO-018
func canSpbs(to []float64, spb, colTimeS float64, bauds ...int) []float64 {
	for _, b := range bauds {
		if s := 1 / (float64(b) * colTimeS); s >= 3 && s <= 1.01*spb {
			to = append(to, s)
		}
	}
	return to
}

// inferCANspb estimates the samples-per-bit from the edge-gap distribution.
// Bit stuffing caps any run at 5 bits, so real captures always contain
// near-single-bit gaps — but not necessarily MANY: a low-transition payload
// (0x33/0xCC-style patterns) can leave one single-bit gap in a sea of 2-bit
// ones, and the old blind low-percentile seeded on the 2-bit cluster and
// halved the rate — auto decode then hallucinated a clean-looking frame
// (found by the sigrok oracle's auto-baud cross-check). Borrow
// inferUARTspb's deterministic cluster walk instead: ascending greedy
// clusters over the sorted gaps, each tried as the 1-bit hypothesis, refined
// by a re-centered mean, and validated by how much of the record it explains
// as integer bit multiples — best fraction wins, ties to the larger period.
// Gaps beyond ~16 candidate bits are idle/interframe spacing, not bit-timing
// evidence, and are excluded from refine and validation.
// TRLC-LINKS: REQ-DSO-018
func inferCANspb(sl sliced) (float64, string) {
	gaps := make([]float64, 0, len(sl.edges))
	for k := 1; k < len(sl.edges); k++ {
		if g := float64(sl.edges[k].i - sl.edges[k-1].i); g >= 2 {
			gaps = append(gaps, g)
		}
	}
	if len(gaps) < 3 {
		return 0, "too few edges / cannot infer baud"
	}
	cands := gapClusters(gaps)
	best, bestFrac := 0.0, -1.0
	kg := make([]float64, 0, len(gaps)) // one candidate's gaps, reused
	for _, cand := range cands {
		if cand < 2.5 { // below the samples/bit floor: a spur cluster
			continue
		}
		kg = kg[:0]
		for _, g := range gaps {
			if g <= 16*cand {
				kg = append(kg, g)
			}
		}
		if len(kg) < 3 {
			continue
		}
		ref := cand
		for range 2 {
			sum, cnt := 0.0, 0
			for _, g := range kg {
				if math.Abs(g-ref) <= 0.35*ref {
					sum += g
					cnt++
				}
			}
			if cnt > 0 {
				ref = sum / float64(cnt)
			}
		}
		good := 0
		for _, g := range kg {
			if m := math.Round(g / ref); m >= 1 && math.Abs(g-m*ref) <= 0.35*ref {
				good++
			}
		}
		// >= keeps the LARGER candidate on an exact tie (candidates ascend).
		if frac := float64(good) / float64(len(kg)); frac >= 0.7 && frac >= bestFrac {
			best, bestFrac = ref, frac
		}
	}
	if best > 0 {
		return best, ""
	}
	return 0, "baud ambiguous — set it explicitly"
}

// canStandardBauds are the common CAN bit rates an inferred rate snaps to.
var canStandardBauds = []float64{10000, 20000, 50000, 83333, 100000, 125000, 250000, 500000, 800000, 1000000}

// snapCANBaud moves an inferred samples-per-bit onto the nearest standard CAN
// rate within 1.5% (the edge-gap estimate of a 500 kbit/s bus reads 502-507
// kbit/s on a live record); otherwise the estimate stands.
// TRLC-LINKS: REQ-DSO-018
func snapCANBaud(spb, colTimeS float64) float64 {
	if !(spb > 0) || !(colTimeS > 0) {
		return spb
	}
	baud := 1 / (spb * colTimeS)
	for _, std := range canStandardBauds {
		if math.Abs(baud-std) <= 0.015*std {
			return 1 / (std * colTimeS)
		}
	}
	return spb
}

// canSOFIdleBits is the recessive run a SOF must follow: longer than bit
// stuffing lets a frame hold one (5 bits), so a record that opens inside a
// frame does not read its next dominant bit as a SOF (bus idle is 11 bits:
// ACK delimiter, end of frame and intermission).
const canSOFIdleBits = 5.5

// canIdleBefore reports whether edge k of sl follows a recessive run of at
// least canSOFIdleBits. A record that opens recessive less than that before
// its first edge may have opened idle or inside a frame: a frame read from
// there stands only when its CRC checks.
// TRLC-LINKS: REQ-DSO-018
func canIdleBefore(sl sliced, k int, spb float64) bool {
	from := 0.0
	if k > 0 {
		from = sl.edges[k-1].x
	}
	return sl.edges[k].x-from >= canSOFIdleBits*spb
}

// canHeader is a frame's start, its SOF through the bits that tell its kind:
// the reader stands at the DLC, or, in a CAN FD frame, at its ESI bit.
// TRLC-LINKS: REQ-DSO-018
type canHeader struct {
	ok                        bool
	r                         *canReader
	sofI0, sofI1, idI0, idEnd int
	id                        int
	extended, remote, fd, brs bool
	brsX                      float64 // where the BRS bit starts
}

// readCANHeader reads a frame's start from sofStart.
// TRLC-LINKS: REQ-DSO-018
func readCANHeader(sl sliced, cfg CANFDCfg, sofStart, spb float64) (h canHeader) {
	r := &canReader{
		S: sl, inverted: cfg.Inverted, pos: sofStart, spb: spb,
		runVal: -1, runLen: 0, stuffOn: true, record: true,
	}
	h.r = r
	// The resync walks the edges from the first one at a sample a bit before
	// the start of frame: an edge lies at or before its sample, so none
	// before that one is near enough to snap to. From the record's first
	// edge, each of a busy record's frames walked all the frames before it.
	r.ei = sort.Search(len(sl.edges), func(k int) bool { return float64(sl.edges[k].i) >= sofStart-spb })

	// SOF — exactly one dominant bit.
	sof, s0, s1, ok := r.readField(1)
	if !ok || sof != 0 {
		return h
	}
	h.sofI0, h.sofI1 = s0, s1

	// 11-bit base identifier (MSB first).
	if h.id, h.idI0, h.idEnd, ok = r.readField(11); !ok {
		return h
	}

	// The bit after the base ID is RTR (standard) or SRR (extended); the next is
	// IDE which disambiguates.
	rtr, _, _, ok := r.readField(1)
	if !ok {
		return h
	}
	ide, _, _, ok := r.readField(1)
	if !ok {
		return h
	}
	if h.extended = ide == 1; h.extended {
		ext, _, extI1, ok2 := r.readField(18)
		if !ok2 {
			return h
		}
		h.id, h.idEnd = h.id<<18|ext, extI1
		if rtr, _, _, ok = r.readField(1); !ok {
			return h
		}
	}
	// FDF: dominant (r0 of a base frame, r1 of an extended one) in classic
	// CAN, recessive in CAN FD, whatever the identifier's length.
	fdf, _, _, ok := r.readField(1)
	if !ok {
		return h
	}
	if h.fd = fdf == 1; !h.fd {
		h.remote = rtr == 1
		if h.extended {
			if _, _, _, ok = r.readField(1); !ok { // r0
				return h
			}
		}
		h.ok = true
		return h
	}
	if _, _, _, ok = r.readField(1); !ok { // res
		return h
	}
	brs, _, _, ok := r.readField(1)
	if !ok {
		return h
	}
	h.brs, h.brsX = brs == 1, r.pos-r.spb
	h.ok = true
	return h
}

// decodeCANOneFrame decodes a single frame starting at sofStart (the SOF bit
// cell start, in fractional samples). Returns ok=false on any truncation/form
// problem so the caller can skip a false SOF candidate. rates are the data
// phase's samples a bit to try on a frame whose BRS bit is set; with known,
// the frame is read at the first though its CRC fails.
// TRLC-LINKS: REQ-DSO-018
func decodeCANOneFrame(sl sliced, cfg CANFDCfg, sofStart, spb float64, rates []float64, known bool) canFrame {
	h := readCANHeader(sl, cfg, sofStart, spb)
	if !h.ok {
		return canFrame{}
	}
	if !h.brs {
		return readCANRest(h, h.r, spb, 0)
	}
	// The rate switches at the BRS bit's sample point, which no bit of the
	// frame tells, but an edge does: the recessive run BRS opens ends at the
	// latest with the stuff bit after five, so the first dominant edge lies
	// none to four data bits after BRS's end (none: an error-active node's
	// ESI). Each count that leaves BRS half a bit to one is read.
	run := math.Inf(1)
	for j := h.r.ei; j < len(sl.edges); j++ {
		if x := sl.edges[j].x - h.brsX; x > 0.4*spb && sl.edges[j].dir == cfg.sofDir() {
			run = x
			break
		}
	}
	var first canFrame
	for _, ds := range rates {
		for esi := range 5 {
			brs := run - float64(esi)*ds
			if brs > 1.02*spb+1 {
				continue
			}
			if brs < 0.5*spb {
				break
			}
			r := *h.r
			r.bits, r.wire = slices.Clone(r.bits), slices.Clone(r.wire)
			r.pos, r.spb = h.brsX+brs, ds
			fr := readCANRest(h, &r, spb, ds)
			if fr.crcOK {
				return fr
			}
			if known && fr.ok && !first.ok {
				first = fr
			}
		}
	}
	if known && len(rates) > 0 {
		return first
	}
	// No rate is known for it: what was read at the nominal one stands, and a
	// mark in place of the rest, to where the bus rests again.
	fr := canFrame{ok: true, noRate: true}
	fr.spans, fr.toks = h.idSpans()
	end := sl.n - 1
	for j := h.r.ei; j < len(sl.edges); j++ {
		if sl.edges[j].x <= h.brsX || sl.edges[j].dir == cfg.sofDir() {
			continue
		}
		next := float64(sl.n)
		if j+1 < len(sl.edges) {
			next = sl.edges[j+1].x
		}
		if next-sl.edges[j].x >= canSOFIdleBits*spb {
			end = sl.edges[j].i
			break
		}
	}
	fr.spans = append(fr.spans, Span{h.r.li0, max(end, h.r.li1), canNoRateText, kindFrameError, 0})
	fr.toks = append(fr.toks, "BRS", canNoRateText)
	fr.endI = h.r.li1
	return fr
}

// idSpans are the spans and tokens of a frame's start.
// TRLC-LINKS: REQ-DSO-018
func (h *canHeader) idSpans() (spans []Span, toks []string) {
	idI0, idEnd := h.idI0, h.idEnd
	idText := fmt.Sprintf("%X", h.id)
	spans = append(spans, Span{h.sofI0, h.sofI1, "SOF", kindSOF, 0}, Span{idI0, idEnd, idText, "id", h.id})
	if h.extended {
		spans = append(spans, Span{idI0, idEnd, "EXT", "ide", 1})
		toks = append(toks, "XID:"+idText)
	} else {
		spans = append(spans, Span{idI0, idEnd, "STD", "ide", 0})
		toks = append(toks, "ID:"+idText)
	}
	if h.remote {
		spans = append(spans, Span{idI0, idEnd, "RTR", "rtr", 1})
		toks = append(toks, "RTR")
	} else {
		spans = append(spans, Span{idI0, idEnd, "DATA", "rtr", 0})
	}
	if h.fd {
		spans = append(spans, Span{idI0, idEnd, "FD", "fd", 1})
		toks = append(toks, "FD")
	}
	return spans, toks
}

// readCANRest reads a frame's rest from r: an FD frame's ESI, the DLC, the
// data and the CRC and ACK. dataSpb is the samples a bit r reads at where the
// rate switched at BRS, 0 where it did not; spb the nominal bit's.
// TRLC-LINKS: REQ-DSO-018
func readCANRest(h canHeader, r *canReader, spb, dataSpb float64) (fr canFrame) {
	spans, toks := h.idSpans()
	fr.dataSpb = dataSpb
	fd, remote := h.fd, h.remote
	if fd {
		if _, _, _, ok := r.readField(1); !ok { // ESI
			return fr
		}
	}

	// DLC (4 bits).
	dlc, dl0, dl1, ok := r.readField(4)
	if !ok {
		return fr
	}
	nBytes := dlc
	if fd {
		nBytes = fdDataLen(dlc)
	} else if nBytes > 8 {
		nBytes = 8
	}
	if remote {
		nBytes = 0 // remote frames carry no data regardless of DLC
	}
	spans = append(spans, Span{dl0, dl1, fmt.Sprintf("DLC:%d", dlc), "dlc", dlc})
	toks = append(toks, fmt.Sprintf("DLC:%d", dlc))

	// Data field.
	var bytes []int
	for range nBytes {
		bval, bi0, bi1, ok2 := r.readField(8)
		if !ok2 {
			return fr
		}
		spans = append(spans, Span{bi0, bi1, FmtByte(bval, "hex"), kindData, bval})
		toks = append(toks, FmtByte(bval, "hex"))
		bytes = append(bytes, bval)
	}

	if fd {
		fr.spans, fr.toks, fr.crcOK = canFDTrailer(r, spb, dataSpb > 0, nBytes, spans, toks)
		fr.bytes = bytes
		fr.endI = int(math.Round(r.pos))
		fr.ok = true
		return fr
	}

	// Classic CRC-15 over the destuffed SOF..data bits.
	want := canCRC15(r.bits)
	r.record = false
	crc, c0, c1, ok := r.readField(15)
	if !ok {
		return fr
	}
	crcTxt := fmt.Sprintf("%04X", crc)
	crcKind := "crc"
	if crc != want || r.stuffErr {
		crcTxt = "!" + crcTxt    // CRC mismatch OR a bit-stuff violation (6 identical
		crcKind = kindFrameError // bits — e.g. an all-dominant/aliased "bus") — flag it,
	} // never pass such garbage off as a clean CAN frame
	spans = append(spans, Span{c0, c1, "CRC:" + crcTxt, crcKind, crc})
	toks = append(toks, "CRC:"+crcTxt)
	fr.crcOK = crcKind == "crc"

	// CRC delimiter — still with stuffing on so a trailing stuff bit (when the CRC
	// ended on a 5-run) is consumed before the fixed-form delimiter. Then stuffing
	// is off for the ACK field.
	if _, _, _, ok2 := r.readField(1); !ok2 {
		// Frame body decoded; just no room for the delimiter/ACK. Keep what we have.
		fr.spans, fr.toks, fr.bytes = spans, toks, bytes
		fr.endI = int(math.Round(r.pos))
		fr.ok = true
		return fr
	}
	r.stuffOn = false
	if ack, a0, a1, ok2 := r.readField(1); ok2 {
		if ack == 0 {
			spans = append(spans, Span{a0, a1, "ACK", "ack", 0})
			toks = append(toks, "ACK")
		} else {
			spans = append(spans, Span{a0, a1, "NAK", "nak", 1})
			toks = append(toks, "NAK")
		}
	}

	fr.spans, fr.toks, fr.bytes = spans, toks, bytes
	fr.endI = int(math.Round(r.pos))
	fr.ok = true
	return fr
}

// canFDTrailer reads a CAN FD frame's CRC field after its data (ISO
// 11898-1): dynamic stuffing ends with the data; a fixed stuff bit, the
// complement of the bit before it, opens the stuff count (the dynamic stuff
// bits modulo 8, Gray coded, and an even parity bit) and follows every four
// bits of the stuff count and the CRC; CRC-17 for up to 16 data bytes,
// CRC-21 past that, over the bits as sent from SOF through the stuff count
// (canFDCRC). The CRC span is "crc" when the stuff count, the fixed stuff
// bits and the CRC all check, a frame error otherwise; a record that ends
// inside the field adds nothing. crcOK says the CRC span checked. The bit rate
// returns to the nominal one, where the frame switched it, at the CRC
// delimiter's sample point.
// TRLC-LINKS: REQ-DSO-018
func canFDTrailer(r *canReader, spb float64, switched bool, nBytes int, spans []Span, toks []string) (outSpans []Span, outToks []string, crcOK bool) {
	width := 17
	if nBytes > 16 {
		width = 21
	}
	stuffs := r.stuffed
	r.stuffOn, r.record = false, false
	prev := 0
	if n := len(r.wire); n > 0 {
		prev = r.wire[n-1]
	}
	fixedOK := true
	var field []int
	c0, c1 := -1, -1
	for k := range 4 + width {
		if k%4 == 0 {
			fsb, ok := r.readRaw()
			if !ok {
				return spans, toks, false
			}
			fixedOK = fixedOK && fsb == 1-prev
		}
		b, ok := r.readRaw()
		if !ok {
			return spans, toks, false
		}
		if k == 4 {
			c0 = r.li0
		}
		c1 = r.li1
		field = append(field, b)
		prev = b
	}
	sc, crc := 0, 0
	for _, b := range field[:4] {
		sc = sc<<1 | b
	}
	for _, b := range field[4:] {
		crc = crc<<1 | b
	}
	n := stuffs % 8
	g := n ^ n>>1
	scOK := sc>>1 == g && (sc^sc>>1^sc>>2^sc>>3)&1 == 0
	want := canFDCRC(append(r.wire, field[:4]...), width)
	text, kind := fmt.Sprintf("%05X", crc), "crc"
	if !scOK || !fixedOK || crc != want || r.stuffErr {
		text, kind = "!"+text, kindFrameError
	}
	spans = append(spans, Span{c0, c1, "CRC:" + text, kind, crc})
	toks = append(toks, "CRC:"+text)
	crcOK = kind == "crc"
	if switched {
		r.toACK(spb)
	} else if _, ok := r.readRaw(); !ok { // CRC delimiter
		return spans, toks, crcOK
	}
	if ack, a0, a1, ok := r.readField(1); ok {
		if ack == 0 {
			spans = append(spans, Span{a0, a1, "ACK", "ack", 0})
			toks = append(toks, "ACK")
		} else {
			spans = append(spans, Span{a0, a1, "NAK", "nak", 1})
			toks = append(toks, "NAK")
		}
	}
	return spans, toks, crcOK
}

// toACK moves r from the CRC delimiter of a frame that switched its rate to
// the ACK bit, at the nominal rate from here. The delimiter is sent at the
// data rate up to its sample point and at the nominal one after it, and may
// last a bit longer until the receivers' ACK arrives (ISO 11898-1): the ACK
// is the dominant level within two nominal bits, the delimiter being
// recessive.
// TRLC-LINKS: REQ-DSO-018
func (r *canReader) toACK(spb float64) {
	r.resync()
	start, dom := r.pos, -1
	if r.inverted {
		dom = 1
	}
	r.pos, r.spb = start+0.8*r.spb+0.2*spb, spb
	for j := r.ei; j < len(r.S.edges) && r.S.edges[j].x <= start+2*spb; j++ {
		if r.S.edges[j].dir == dom && r.S.edges[j].x > start {
			r.pos = r.S.edges[j].x
			return
		}
	}
}

// canFDCRC is CAN FD's CRC-17 or CRC-21 (by width) from a register of a one
// and zeros over the bits as sent.
// TRLC-LINKS: REQ-DSO-018
func canFDCRC(bits []int, width int) int {
	poly := 0x1685B
	if width == 21 {
		poly = 0x102899
	}
	mask := 1<<width - 1
	crc := 1 << (width - 1)
	for _, b := range bits {
		next := ((crc >> (width - 1)) & 1) ^ (b & 1)
		crc = (crc << 1) & mask
		if next != 0 {
			crc ^= poly
		}
	}
	return crc
}
