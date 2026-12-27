// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"slices"
	"strings"
)

// chanceReading reports a reading its bus never gives, or gives no more
// surely than another line does by chance: a piece of a line too short to
// tell, which a slower look tells. s is the slicing of the line read (the
// clock's, of a pair).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func chanceReading(r Result, s *sliced) bool {
	switch r.Proto {
	case protoUART:
		return uartOffCells(r, s) || (len(r.Bytes) < 8 && r.SPB > 0 && uartFragment(r, s))
	case protoManchester:
		// every bit alike is a square wave (a stepper's STEP pulses), and so
		// is one whose ramp slips a half period once (FF 00 00)
		return bitTurns(r.Bytes) <= 1
	case protoIRRC5:
		return rc5AllOnes(r) || rc5OffHalves(r, s)
	case protoI2C:
		return i2cEmpties(r) >= 2
	}
	return false
}

// bitTurns is how often the bits of b, the high one first, change.
// TRLC-LINKS: REQ-DSO-018
func bitTurns(b []int) int {
	n, last := 0, -1
	for _, v := range b {
		for k := 7; k >= 0; k-- {
			bit := v >> k & 1
			if last >= 0 && bit != last {
				n++
			}
			last = bit
		}
	}
	return n
}

// uartRuns calls f with each run of the line at the level UART's start bit
// has (start) or its idle has, but for the first and the last, which the
// record cuts, in bits.
// TRLC-LINKS: REQ-DSO-018
func uartRuns(r Result, s *sliced, f func(bits float64, start bool)) {
	if !(r.SPB > 0) {
		return
	}
	for i := 1; i < len(s.edges); i++ {
		low := s.edges[i-1].dir < 0
		f((s.edges[i].x-s.edges[i-1].x)/r.SPB, low != r.Inverted)
	}
}

// uartOffCells reports a UART reading whose line leaves its idle level for
// times that are no whole bits: such a run lies inside one character, whose
// edges all fall on its bit cells. One in five may be off (noise).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func uartOffCells(r Result, s *sliced) bool {
	if r.SPB < 8 { // a sample is an eighth of a bit and more
		return false
	}
	runs, off := 0, 0
	uartRuns(r, s, func(bits float64, start bool) {
		if start && bits < 9.5 {
			runs++
			if math.Abs(bits-math.Round(bits)) > 0.25 || bits < 0.5 {
				off++
			}
		}
	})
	return off >= 2 && off*5 > runs
}

// uartFragment reports a UART reading of a few characters that is as likely a
// piece of another line: a character misframed after the first, characters at
// no one pitch in a message (CAN's stuffed bits; a UART's follow each other
// evenly), a line of runs of one and two bits only, which is Manchester's, and
// fewer than four characters that are not framed whole: no idle before, after
// or between them, characters dropped, or a one-bit pulse taken for an 0xFF
// (CAN's acknowledge).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func uartFragment(r Result, s *sliced) bool {
	n, told, first, last, end, dropped := 0, 0, 0, 0, 0, false
	least, most := math.Inf(1), 0.0
	between := false // an idle of a character and more between two
	for _, sp := range r.Spans {
		switch sp.Kind {
		case kindFrameError:
			if n > 0 {
				return true
			}
		case "gap":
			dropped = true
		case kindData:
			if pitch := float64(sp.I0-last) / r.SPB; n > 0 {
				if pitch < 20 {
					least, most = min(least, pitch), max(most, pitch)
				} else {
					between = true
				}
			}
			if n == 0 {
				first = sp.I0
			}
			n++
			last, end = sp.I0, sp.I1
			if sp.Val&0xff != 0xff {
				told++
			}
		}
	}
	if most-least > 0.5 {
		return true
	}
	runs, long := 0, 0
	uartRuns(r, s, func(bits float64, _ bool) {
		if bits <= 10.5 {
			runs++
			if bits > 2.5 {
				long++
			}
		}
	})
	if runs >= 8 && long == 0 {
		return true
	}
	// the line's rest before the first character and after the last
	before, after := first, s.n-end
	for _, e := range s.edges {
		if float64(e.i) < float64(first)-0.5*r.SPB {
			before = first - e.i
		}
		if float64(e.i) > float64(end)+0.5*r.SPB {
			after = e.i - end
			break
		}
	}
	idle := between || float64(max(before, after)) > 9.5*r.SPB
	return n < 4 && (!idle || dropped || told < 2)
}

// rc5AllOnes reports an RC-5 reading of nothing but ones, address 31 and
// command 63: a square wave, such as the preamble of a sensor's burst.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func rc5AllOnes(r Result) bool {
	for i, v := range r.Bytes {
		if v != []int{0x1f, 0x3f}[i%2] {
			return false
		}
	}
	return len(r.Bytes) > 0
}

// rc5OffHalves reports an RC-5 reading whose marks and spaces are not its half
// bits, one or two of 889 us: another remote's pulses, which round to them (550
// and 1650 us). A receiver makes marks longer by what it takes from the spaces,
// up to some 200 us. One run in five may be off (noise).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func rc5OffHalves(r Result, s *sliced) bool {
	if !(r.SPB > 0) || len(r.Spans) == 0 {
		return false
	}
	half := r.SPB / 2
	m, high := irMarks(*s, 889e-6/half, false)
	if high != r.Inverted {
		m, _ = irMarks(*s, 889e-6/half, true)
	}
	from, to := float64(r.Spans[0].I0)-1, float64(r.Spans[len(r.Spans)-1].I1)+1
	runs, off := 0, 0
	count := func(d float64) {
		if d < 2.5*half {
			runs++
			if min(math.Abs(d-half), math.Abs(d-2*half)) > .3*half {
				off++
			}
		}
	}
	for i := range m {
		if m[i].x0 < from || m[i].x1 > to {
			continue
		}
		count(m[i].x1 - m[i].x0)
		if i+1 < len(m) && m[i+1].x1 <= to {
			count(m[i+1].x0 - m[i].x1)
		}
	}
	return off*5 > runs
}

// i2cEmpties counts an I2C reading's STOPs without a transfer: right after a
// START, or after another STOP. No master sends one; a data line moving while
// a clock rests high does.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func i2cEmpties(r Result) int {
	n, last := 0, ""
	for _, sp := range r.Spans {
		if sp.Kind == kindStop && (last == kindStart || last == kindStop) {
			n++
		}
		last = sp.Kind
	}
	return n
}

// square reports a line that is one square wave over the whole record: every run
// between two edges as long as the others at its level, and the parts before the
// first edge and after the last no longer. A clock that pauses is none, though it
// pause but at the record's ends: a lone SPI byte of 0x55 is two squares between.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) square() bool {
	const least, off = 2, 0.1 // the whole runs a level must show; how far one may be off, or a sample and a half
	if !s.ok {
		return false
	}
	var runs [2][]float64 // by level
	for k := 1; k < len(s.edges); k++ {
		level := 0
		if s.edges[k-1].dir > 0 {
			level = 1
		}
		runs[level] = append(runs[level], s.edges[k].x-s.edges[k-1].x)
	}
	if min(len(runs[0]), len(runs[1])) < least {
		return false
	}
	usual := [2]float64{medianOf(runs[0]), medianOf(runs[1])}
	within := func(level int, part float64) bool {
		return part <= usual[level]+max(1.5, off*usual[level])
	}
	for level, of := range runs {
		for _, run := range of {
			if !within(level, run) || run < usual[level]-max(1.5, off*usual[level]) {
				return false
			}
		}
	}
	head, tail := s.edges[0], s.edges[len(s.edges)-1]
	before, after := 1, 0
	if head.dir > 0 {
		before = 0
	}
	if tail.dir > 0 {
		after = 1
	}
	return within(before, head.x) && within(after, float64(s.n-1)-tail.x)
}

// alternatingBytes reports clock c clocking bytes of 0x55 or 0xAA on line d: c
// runs in bursts of whole bytes, still between them (of a burst the record cuts
// at one end, two bytes do), and in every burst d turns with each bit,
// on the clock's edges; between two bursts it may go once to the level it idles
// at. d is then as even a line as its clock, which no measure
// of evenness tells apart.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func alternatingBytes(c *clockInfo, d *sliced) bool {
	const (
		still = 4  // half periods without an edge that end a burst
		least = 32 // the edges, two bytes', a cut burst shows
	)
	if !c.ok || !(c.hp > 0) || c.uniFrac <= 0.72 || !d.ok {
		return false
	}
	e, gap := c.s.edges, still*c.hp
	bursts, k := 0, 0
	for from := 0; from < len(e); {
		to := from + 1
		for to < len(e) && e[to].x-e[to-1].x < gap {
			to++
		}
		burst := e[from:to]
		n, first, last := len(burst), burst[0].x, burst[to-from-1].x
		head, tail := from == 0 && first < gap, to == len(e) && float64(c.s.n)-last < gap
		from = to
		if !turnsEveryBit(burst, d) {
			return false
		}
		turns, parked := 0, 0
		for ; k < len(d.edges) && d.edges[k].x <= last+gap/2; k++ {
			x := d.edges[k].x
			if x < first-gap/2 {
				if parked++; parked > 1 {
					return false // data moving while the clock is still
				}
				continue // back to the level it idles at
			}
			turns++
		}
		if head || tail {
			if head != tail && n >= least {
				bursts++
			}
			continue
		}
		if n%16 != 0 || turns < n/2-1 || turns > n/2+1 {
			return false
		}
		bursts++
	}
	return bursts > 0
}

// swdByChance reports an SWD reading that leaves cycles unexplained and holds no
// line reset, of a clock that runs in bursts of whole bytes or with one transfer
// read over and over: an SPI bus's message whose bits hold a request, an OK and a
// word whose parity checks. A message sent again and again shows that one transfer
// again and again, so their number proves nothing (one 8-byte message in twelve
// read so), nor do different words: sampled where the data line moves, the message's
// one transfer reads another word each time, half of them with a parity that checks. A
// probe that clocks SWD out in bytes sends nothing beside its transfers but idle and
// resets. On a clock that runs on, read clear of the data's edges, two transfers or more, all different, are SWD's, and so is
// a transfer read twice beside a line reset, its fifty ones, on a clock that runs on.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func swdByChance(r Result, clk, dio *sliced) bool {
	if r.Cover >= 0.98 || swdResetRead(r) {
		return false
	}
	if byteBursts(clk) != nil || swdParitiesFail(r) || swdReadsRace(r, clk, dio) {
		return true
	}
	whole, distinct := swdWholeReads(r), swdDistinctReads(r)
	return !swdLineReset(r) && whole >= 2 && distinct < 2
}

// plain reports a line that is a square wave, or shows too few edges to be told
// from one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) plain() bool {
	const few = 6
	return s.ok && len(s.edges) < few || s.square()
}

// swdReadsRace reports an SWD reading whose read words are taken at the edges the
// data moves on: an SPI bus's, which launches its bits where SWD reads a target's. A
// target launches them half a cycle before.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func swdReadsRace(r Result, clk, dio *sliced) bool {
	at, off := 0, 0     // data edges on the falls the words are read at, and on the rises between
	words, same := 0, 0 // read words, and those that the rises read too
	read := false
	for _, s := range r.Spans {
		if s.Kind != kindData && s.Kind != kindParityError {
			continue
		}
		if strings.HasPrefix(s.Text, "RDP") || strings.HasPrefix(s.Text, "RAP") {
			read = true
			continue
		}
		if len(strings.TrimPrefix(s.Text, "!")) != 8 || !read {
			read = read && s.Text == "OK"
			continue
		}
		read = false
		word, n := 0, 0
		j := 0
		for k, e := range clk.edges {
			if e.x < float64(s.I0)-1 || n == 32 {
				continue
			}
			if e.dir > 0 {
				word |= logicAt(dio, e.x) << n
				n++
			}
			for j < len(dio.edges) && dio.edges[j].x < e.x-r.SPB/8 {
				j++
			}
			if k > 0 && j < len(dio.edges) && dio.edges[j].x <= e.x+r.SPB/8 {
				if e.dir > 0 {
					off++
				} else {
					at++
				}
			}
		}
		words++
		if word == s.Val {
			same++
		}
	}
	return same < words && at > 2*off // all the same: read at the rises, clear of them
}

// swdLineReset reports an SWD reading with a line reset, fifty ones or more.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func swdLineReset(r Result) bool {
	return slices.ContainsFunc(r.Spans, func(s Span) bool { return s.Text == "LINERESET" })
}

// swdParitiesFail reports an SWD reading of which a transfer in four or more fails
// its data's parity, as half of those read by chance do. Not beside a line reset:
// such a probe's target may launch its data late, and the reads fail now and then.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func swdParitiesFail(r Result) bool {
	bad := r.count(kindParityError)[0]
	return bad > 0 && 3*bad >= swdWholeReads(r) && !swdLineReset(r)
}

// SWDProven reports an SWD reading that nothing but SWD gives: a line reset and
// the identity read after it, or two whole transfers with their parities right,
// different ones or in a clock whose every cycle they and the idle explain, and
// few that fail.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func SWDProven(r Result) bool {
	return r.Proto == protoSWD && r.OK && (swdResetRead(r) || swdWholeReads(r) >= 2 && !swdParitiesFail(r) && (r.Cover >= 0.98 || swdDistinctReads(r) >= 2))
}

// SWDIdentified reports an SWD reading with a target's identity read after a line
// reset, which no other bus's bits give.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func SWDIdentified(r Result) bool { return r.Proto == protoSWD && r.OK && swdResetRead(r) }

// turnsEveryBit reports a line that reads the other level at each clock of a
// burst, sampled on the clock's rises or on its falls.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func turnsEveryBit(burst []edge, d *sliced) bool {
	held := [2]int{} // the bits alike with the one before, by the clock's edge
	for k := 2; k < len(burst); k++ {
		if logicAt(d, burst[k].x) == logicAt(d, burst[k-2].x) {
			held[k&1]++
		}
	}
	return min(held[0], held[1]) == 0
}

// sameLine reports two channels that carry one signal: nearly every edge of
// either has the other's beside it, the same way: within a quarter of a run where a
// run is a few samples, for a quadrature encoder's lines are half a run apart.
// TRLC-LINKS: REQ-DSO-018
func sameLine(a, b *sliced) bool {
	if !a.ok || !b.ok || len(a.edges) < 4 || 10*len(a.edges) < 9*len(b.edges) || 10*len(b.edges) < 9*len(a.edges) {
		return false
	}
	runs := make([]float64, 0, len(a.edges))
	for k := 1; k < len(a.edges); k++ {
		runs = append(runs, a.edges[k].x-a.edges[k-1].x)
	}
	usual := medianOf(runs)
	near := min(max(1, 0.1*usual), 0.25*usual)
	beside, at := 0, 0
	for _, e := range a.edges {
		for at < len(b.edges) && e.x-b.edges[at].x > near {
			at++
		}
		if at < len(b.edges) && math.Abs(e.x-b.edges[at].x) <= near && e.dir == b.edges[at].dir {
			beside++
			at++
		}
	}
	return 10*beside >= 9*len(a.edges)
}
