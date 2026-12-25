// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import "testing"

// chanceChars is a UART reading of characters of value v, ten samples a bit,
// that start at the samples at.
// TRLC-LINKS: REQ-DSO-018
func chanceChars(v int, at ...int) Result {
	r := Result{OK: true, Proto: protoUART, SPB: 10}
	for _, i := range at {
		r.Bytes = append(r.Bytes, v)
		r.Spans = append(r.Spans, Span{Kind: kindData, Val: v, I0: i, I1: i + 90})
	}
	return r
}

// chanceLine is a line of n samples, high at first, with an edge at each of
// the samples at.
// TRLC-LINKS: REQ-DSO-018
func chanceLine(n int, at ...int) *sliced {
	s := &sliced{ok: true, n: n, first: 1}
	dir := -1
	for _, i := range at {
		s.edges = append(s.edges, edge{i: i, x: float64(i), dir: dir})
		dir = -dir
	}
	return s
}

// A piece of another line that reads as a bus by chance is no reading, and
// the like piece of the bus itself is one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAPieceOfAnotherLineIsNoReading(t *testing.T) {
	with := func(r Result, sp ...Span) Result { r.Spans = append(r.Spans, sp...); return r }
	bytes := func(proto string, b ...int) Result { return Result{OK: true, Proto: proto, Bytes: b} }
	i2c := func(kinds ...string) Result {
		r := Result{OK: true, Proto: protoI2C}
		for _, k := range kinds {
			r.Spans = append(r.Spans, Span{Kind: k})
		}
		return r
	}
	quiet := chanceLine(2000)
	full := chanceLine(320)
	for _, tc := range []struct {
		name   string
		r      Result
		s      *sliced
		chance bool
	}{
		{"UART, three characters after an idle", chanceChars(0x48, 200, 300, 400), quiet, false},
		{"UART, three characters that fill the record", chanceChars(0x48, 10, 110, 210), full, true},
		{"UART, five characters that fill the record", chanceChars(0x48, 10, 110, 210, 310, 410), chanceLine(520), false},
		{"UART, five at no one pitch", chanceChars(0x48, 200, 300, 406, 506, 606), quiet, true},
		{"UART, five, the last misframed", with(chanceChars(0x48, 200, 300, 400, 500, 600), Span{Kind: kindFrameError}), quiet, true},
		{"UART, three, more dropped", with(chanceChars(0x48, 200, 300, 400), Span{Kind: "gap"}), quiet, true},
		{"UART, three 0xFF", chanceChars(0xff, 200, 300, 400), quiet, true},
		{"UART, runs of one and two bits", chanceChars(0x55, 200, 300, 400, 500), chanceLine(2000, 200, 210, 230, 240, 260, 270, 280, 300, 310, 330), true},
		{"UART, runs on the bit cells", chanceChars(0x48, 200, 300, 400, 500), chanceLine(2000, 200, 240, 250, 280, 300, 340), false},
		{"UART, runs off the bit cells", chanceChars(0x48, 200, 300, 400, 500), chanceLine(2000, 200, 235, 250, 285, 300, 345), true},
		{"Manchester, all bits alike", bytes(protoManchester, 0xff, 0xff, 0xff), quiet, true},
		{"Manchester, data", bytes(protoManchester, 0xff, 0xa5), quiet, false},
		{"RC-5, all ones", bytes(protoIRRC5, 0x1f, 0x3f, 0x1f, 0x3f), quiet, true},
		{"RC-5, a key", bytes(protoIRRC5, 0x05, 0x35), quiet, false},
		{"I2C, two empty STOPs", i2c(kindStart, kindStop, kindStart, kindStop), quiet, true},
		{"I2C, transfers", i2c(kindStart, kindAddr, kindStop, kindStart, kindAddr, kindStop), quiet, false},
	} {
		if got := chanceReading(tc.r, tc.s); got != tc.chance {
			t.Errorf("%s: by chance %v, want %v", tc.name, got, tc.chance)
		}
	}
}
