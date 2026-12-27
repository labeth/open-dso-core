// ENGMODEL-OWNER-UNIT: FU-DSO-DECODEDLINES

package decodedlines

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TRLC-LINKS: REQ-DSO-018
func uart(text string, start uint64) []Event {
	var ev []Event
	for i := range len(text) {
		ev = append(ev, Event{Kind: EventData, Value: uint32(text[i]), Sample: start + uint64(i)*4340})
	}
	return ev
}

// A stream armed inside a character reads its rest as an error, and on a
// busy line re-syncs over a few more (garbled units, another error) before
// its first good frame - all inside the record's history, where the FPGA's
// trigger is not live, so a stream stopping on errors runs on: the
// transcript must not show errors it could not stop on. Errors after the
// history count and fill their slots; a software-decoded stream (protocols
// past the tenth but MIDI) has no such window.
// TRLC-LINKS: REQ-DSO-018
func TestErrorsInTheStartHistoryAreTheCutFrame(t *testing.T) {
	for _, proto := range []int{1, 2, 3, 4, 6, 9, 13, 11} {
		tr := New(proto, 100)
		ev := []Event{{Kind: EventError, Sample: 900}}
		ev = append(ev, uart("A", 5000)...)
		ev = append(ev, Event{Kind: EventError, Sample: 9000})
		ev = append(ev, uart("B", 900+HistorySamples-10)...)
		ev = append(ev, Event{Kind: EventError, Sample: 900 + HistorySamples})
		ev = append(ev, uart("C", 900+HistorySamples+4000)...)
		tr.Add(ev)
		tr.Flush()
		errs, cut := uint64(1), uint64(2)
		if proto == 11 {
			errs, cut = 3, 0
		}
		if tr.Errors != errs || tr.Cut != cut || tr.Units != 3 {
			t.Fatalf("protocol %d: errors %d cut %d units %d", proto, tr.Errors, tr.Cut, tr.Units)
		}
	}
}

// Lines built in one transcript cross the wire and re-form, indices and
// counters intact, in another; the formatting matches.
// TRLC-LINKS: REQ-DSO-018
func TestEncodeDecodeAppend(t *testing.T) {
	w := New(1, 64)
	w.Add(uart("Hello, scope! 0123456789abcdef", 1000))
	w.Add([]Event{{Kind: EventError, Sample: 1000 + HistorySamples}, {Kind: EventRetained}})
	w.Flush()
	buf := make([]byte, 4096)
	b, err := DecodeLines(buf[:w.EncodeLines(0, buf)])
	if err != nil {
		t.Fatal(err)
	}
	if b.Base != 0 || b.Next != 2 || len(b.Lines) != 2 || !b.TriggerHint || b.Counters.Units != 30 || b.Counters.Errors != 1 {
		t.Fatalf("batch %+v", b)
	}
	g := New(1, 64)
	for i, l := range b.Lines {
		g.Append(b.Indices[i], l)
	}
	g.SetCounters(b.Counters)
	for i := range 2 {
		if g.Format(i) != w.Format(i) {
			t.Fatalf("line %d: %q vs %q", i, g.Format(i), w.Format(i))
		}
	}
	if !strings.HasSuffix(g.Format(1), "23456789abcdef!") {
		t.Fatalf("line 1 %q", g.Format(1))
	}
}

// A batch too small for every line stops at a line boundary, and the next
// request continues from there.
// TRLC-LINKS: REQ-DSO-018
func TestEncodePagesAndGaps(t *testing.T) {
	w := New(1, 1024)
	for i := range 100 {
		w.Add(uart("0123456789abcdef", uint64(i)*100000))
	}
	buf := make([]byte, batchHeader+3*(18+16))
	b, _ := DecodeLines(buf[:w.EncodeLines(0, buf)])
	if len(b.Lines) != 3 || b.Indices[2] != 2 {
		t.Fatalf("page of %d lines", len(b.Lines))
	}
	g := New(1, 1024)
	g.Append(0, b.Lines[0])
	g.Append(5, b.Lines[1]) // a gap of four lines
	if g.Next() != 6 || g.At(2).Note != "GAP" {
		t.Fatalf("gap: next %d note %q", g.Next(), g.At(2).Note)
	}
}

// Wide units (MIL-1553 words) keep four bytes; byte units travel as one.
// TRLC-LINKS: REQ-DSO-018
func TestEncodeWidths(t *testing.T) {
	w := New(7, 16)
	w.Add([]Event{{Kind: EventData, Value: 0xa55a}, {Kind: EventData, Value: 0x12}})
	w.Flush()
	buf := make([]byte, 256)
	n := w.EncodeLines(0, buf)
	b, err := DecodeLines(buf[:n])
	if err != nil || len(b.Lines) != 1 || b.Lines[0].Vals[0] != 0xa55a || b.Lines[0].Vals[1] != 0x12 || n != batchHeader+18+8 {
		t.Fatalf("wide: %v %+v n=%d", err, b, n)
	}
	u := New(1, 16)
	u.Add(uart("ab", 0))
	u.Flush()
	if n := u.EncodeLines(0, buf); n != batchHeader+18+2 {
		t.Fatalf("byte line %d bytes", n)
	}
}

// The rate is units per second of signal time: a 115200 Bd byte every
// 4340 two-nanosecond samples is 115200/10 bytes a second, whatever wall
// clock the stream took to start.
// TRLC-LINKS: REQ-DSO-018
func TestRateIsSignalTime(t *testing.T) {
	w := New(1, 64)
	if _, ok := w.Rate(); ok {
		t.Fatal("rate on an empty transcript")
	}
	w.Add(uart(strings.Repeat("Hi U....", 40), 5000))
	r, ok := w.Rate()
	want := 1 / (4340 * 2e-9)
	if !ok || r < want*0.99 || r > want*1.01 {
		t.Fatalf("rate %.0f/s ok=%v, want %.0f/s", r, ok, want)
	}
	// Lines built by the worker arrive with its counters, which also count
	// units decoded before the first line held here (HW: 26 k/s on 8.8 k/s).
	g := New(1, 64)
	for i := range w.Count() {
		g.Append(w.Base()+i, *w.At(i))
	}
	g.SetCounters(Counters{Units: 3 * w.Units})
	if r, ok := g.Rate(); !ok || r < want*0.99 || r > want*1.01 {
		t.Fatalf("line-mode rate %.0f/s ok=%v, want %.0f/s", r, ok, want)
	}
}

// The rate goes on past 2^31 units, six hours of 100 k/s: the count is wider than
// the scopes' 32-bit int.
// TRLC-LINKS: REQ-DSO-018
func TestRatePast31BitsOfUnits(t *testing.T) {
	w := New(1, 4)
	w.Add(uart(strings.Repeat("Hi U....", 40), 5000))
	units := &w.lineUnits
	*units = int64(math.MaxInt32) // an int64 on every scope, or this does not compile
	w.push(Line{Sample: w.first + 5e8*3600*6, N: 16})
	if r, ok := w.Rate(); !ok || r < 99e3 || r > 100e3 {
		t.Errorf("%.0f units a second, %v", r, ok)
	}
}

// An I2C stream's rate counts what its total does, the address bytes among them:
// reads of one register show two bytes a transfer, not one.
// TRLC-LINKS: REQ-DSO-018
func TestI2CRateCountsTheAddresses(t *testing.T) {
	w := New(2, 256)
	const transfer = 50000 // 100 us
	for i := range uint64(200) {
		w.Add([]Event{
			{Kind: EventStart, Sample: i * transfer, Protocol: 2},
			{Kind: EventData, Value: 0xA0, Count: 1, Sample: i*transfer + 100, Protocol: 2},
			{Kind: EventData, Value: 0x12, Sample: i*transfer + 4600, Protocol: 2},
			{Kind: EventEnd, Sample: i*transfer + 9000, Protocol: 2},
		})
	}
	r, ok := w.Rate()
	want := float64(w.Units) / (200 * transfer * 2e-9)
	if !ok || r < want*0.98 || r > want*1.02 {
		t.Fatalf("%.0f units a second, want %.0f: %d units in 20 ms", r, want, w.Units)
	}
}

// TestCANLinesNoteTheIdentity: a CAN frame's end carries its identity, and
// its line is noted with it: a standard frame's identifier, an extended
// one's X-prefixed, an FD frame's " FD", a remote frame's " RTR".
// TRLC-LINKS: REQ-DSO-018
func TestCANLinesNoteTheIdentity(t *testing.T) {
	tr := New(6, 100)
	frame := func(at uint64, id uint32, data ...uint32) []Event {
		ev := []Event{{Kind: EventStart, Sample: at}}
		for k, d := range data {
			ev = append(ev, Event{Kind: EventData, Sample: at + uint64(k+1)*100, Value: d})
		}
		return append(ev, Event{Kind: EventEnd, Sample: at + 1000, Value: id})
	}
	ev := frame(HistorySamples+1000, 0x123, 0x55, 0xaa)
	ev = append(ev, frame(HistorySamples+5000, 1<<31|1<<29|0x1abcdef0)...)
	ev = append(ev, frame(HistorySamples+9000, 1<<30|0x7ff, 1, 2, 3)...)
	tr.Add(ev)
	if tr.Next() != 3 {
		t.Fatalf("%d lines, want 3", tr.Next())
	}
	if l := tr.At(0); l.Note != "123" || l.N != 2 || l.Vals[0] != 0x55 {
		t.Fatalf("standard frame: note %q, %d units", l.Note, l.N)
	}
	if l := tr.At(1); l.Note != "X1ABCDEF0 RTR" || l.N != 0 {
		t.Fatalf("extended remote frame: note %q, %d units", l.Note, l.N)
	}
	if l := tr.At(2); l.Note != "7FF FD" || l.N != 3 {
		t.Fatalf("FD frame: note %q", l.Note)
	}
}

// Losses close together are one burst, a later one the next, timed from the
// stream's first event; the newest are kept, and they and the reader's looks
// cross the worker's wire.
// TRLC-LINKS: REQ-DSO-018
func TestLossBurstsCrossTheWire(t *testing.T) {
	const second = 500_000_000 // samples
	w := New(9, 64)
	w.Add([]Event{{Kind: EventData, Sample: 7 * second}})
	w.Add([]Event{{Kind: EventLoss, Sample: 67 * second, Count: 5}, {Kind: EventLoss, Sample: 67*second + 1000, Count: 7}})
	for i := range uint64(LossBursts) {
		w.Add([]Event{{Kind: EventLoss, Sample: (100 + 10*i) * second, Count: 1}})
	}
	if w.Bursts != LossBursts+1 || w.Lost != 12+LossBursts || w.Last[0].At != 93*time.Second || w.Last[LossBursts-1].At != 163*time.Second {
		t.Fatalf("bursts %d, lost %d, kept %v", w.Bursts, w.Lost, w.Last)
	}
	x := New(9, 64)
	x.Add([]Event{{Kind: EventData, Sample: 7 * second}, {Kind: EventLoss, Sample: 67 * second, Count: 5}, {Kind: EventLoss, Sample: 67*second + 1000, Count: 7}})
	if x.Bursts != 1 || x.Last[0] != (LossBurst{60 * time.Second, 12}) {
		t.Fatalf("two losses 2 us apart: %d bursts, %v", x.Bursts, x.Last[0])
	}
	w.Look(700, 3*time.Millisecond)
	w.Look(20, time.Millisecond)
	w.Ends = 9
	buf := make([]byte, 4096)
	b, err := DecodeLines(buf[:w.EncodeLines(0, buf)])
	if err != nil || !reflect.DeepEqual(b.Counters, w.Counters) || b.Counters.FifoHigh != 700 || b.Counters.Gap != 3*time.Millisecond {
		t.Fatalf("over the wire: %+v, want %+v (%v)", b.Counters, w.Counters, err)
	}
}

// Errors are told among what was seen: a MIL-1553 source with one bad word in
// three read as half its words bad, the bad one not being a unit; a frame's
// failed check is one frame's, not a byte's.
// TRLC-LINKS: REQ-DSO-018
func TestErrorsAreAmongWhatWasSeen(t *testing.T) {
	word := New(8, 16)
	word.Units, word.Errors = 200, 100
	if n, as := word.Checked(); n != 300 || as != "words" {
		t.Errorf("one bad word in three: among %d %s", n, as)
	}
	can := New(6, 16)
	var ev []Event
	for range 9 {
		ev = append(ev, Event{Kind: EventData}, Event{Kind: EventData}, Event{Kind: EventEnd})
	}
	can.Add(append(ev, Event{Kind: EventError, Sample: 2 * HistorySamples}))
	if n, as := can.Checked(); can.Errors != 1 || n != 10 || as != "frames" {
		t.Errorf("one bad frame in ten: %d errors among %d %s", can.Errors, n, as)
	}
}

// TRLC-LINKS: REQ-DSO-018
func TestStreamModeSaysTheGaps(t *testing.T) {
	const mode = "gap-free, the FPGA's decoded events"
	if StreamMode(mode, 0) != mode || StreamMode(mode, 1) != "with gaps, the FPGA's decoded events" || StreamMode("captures, 3 % read", 1) != "captures, 3 % read" {
		t.Error("the mode after a loss")
	}
}
