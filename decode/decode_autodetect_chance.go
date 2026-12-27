// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import "math"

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
// between two edges as long as the others at its level.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) square() bool {
	const least, off = 2, 0.1 // the whole runs a level must show; how far one may be off, or a sample and a half
	if !s.ok {
		return false
	}
	var first [2]float64
	var n [2]int
	for k := 1; k < len(s.edges); k++ {
		level, run := 0, s.edges[k].x-s.edges[k-1].x
		if s.edges[k-1].dir > 0 {
			level = 1
		}
		if n[level]++; n[level] == 1 {
			first[level] = run
		} else if math.Abs(run-first[level]) > max(1.5, off*first[level]) {
			return false
		}
	}
	return min(n[0], n[1]) >= least
}
