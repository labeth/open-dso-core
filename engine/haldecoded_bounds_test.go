// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"maps"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/decodedlines"
	"github.com/labeth/open-dso-core/hal"
)

// The bounds a step of the decoded stream keeps, stated apart from the
// code's: a decode's new edges, the edges of the longest window decoded,
// the edges a step takes, and the queued events.
const (
	boundPieceEdges  = 8192
	boundWindowEdges = 65536
	boundStepEdges   = 32 * boundPieceEdges
	boundEvents      = 131072 + 1 // and the loss that ends them
	// boundDecodeBytes is the most one decode allocates: 13 MB, Modbus's
	// (Miller's took 170 MB and an encoder's 142 MB of an unbounded push).
	boundDecodeBytes = 20 << 20
)

// quietStream is a stream of codes that is started and stopped, no more.
type quietStream struct{ stops int }

// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func (*quietStream) Kinds() []hal.Payload { return []hal.Payload{hal.PayloadCodes} }

// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func (*quietStream) Start(hal.StreamSpec) error { return nil }

// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func (*quietStream) Lease(ctx context.Context) (hal.StreamBlock, error) {
	<-ctx.Done()
	return hal.StreamBlock{}, ctx.Err()
}

// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func (*quietStream) Release(hal.StreamBlock) {}

// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func (s *quietStream) Stop() error { s.stops++; return nil }

// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func (*quietStream) Faults() hal.StreamFaults { return hal.StreamFaults{} }

// decodeSeen is what the decodes of a stream took.
type decodeSeen struct {
	decodes, edges int    // decodes run, the most edges of a line in one
	bytes          uint64 // the most one allocated
}

// levelEdges counts the changes of level of digital codes.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func levelEdges(codes []uint8) (n int) {
	for i := 1; i < len(codes); i++ {
		if (codes[i] >= 128) != (codes[i-1] >= 128) {
			n++
		}
	}
	return n
}

// boundsRig is a cycle whose stream of proto runs at sampleS, planned for
// the rate baud, and what its decodes take.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func boundsRig(tb testing.TB, proto, baud int, sampleS float64) (*HALCycle, *quietStream, *decodeSeen) {
	tb.Helper()
	name, ok := decodedName(proto)
	d, found := LookupSerialDecoder(proto)
	feature, longest, quiet, known := decode.StreamTiming(name, float64(baud))
	if !ok || !found || !known {
		tb.Fatalf("protocol %d streams nothing", proto)
	}
	seen := &decodeSeen{}
	inner := d.Decode
	d.Decode = func(a, b []uint8, sampleS float64, p SerialParams) decode.Result {
		seen.decodes++
		seen.edges = max(seen.edges, levelEdges(a), levelEdges(b))
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		r := inner(a, b, sampleS, p)
		runtime.ReadMemStats(&m1)
		seen.bytes = max(seen.bytes, m1.TotalAlloc-m0.TotalAlloc)
		return r
	}
	st := &quietStream{}
	c := &HALCycle{}
	c.cfg.Logf = tb.Logf
	s := &c.dec
	s.epoch, s.st, s.trig, s.mask = 1, st, StreamManual, 0xffff
	s.p = SerialParams{Proto: proto, Baud: baud, Threshold: 128, HaveThr: true, ThresholdB: 128, HaveThrB: true, Addr: -1, RW: 2}
	s.decoder, s.name, s.twoLine = d, name, ClockedTwoLine(proto)
	s.feature, s.longest, s.quiet = feature, longest, quiet
	s.active, s.running = true, true
	c.decodedTiming(sampleS)
	return c, st, seen
}

// queueLevels queues n samples of the levels at gives for the decoder.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func queueLevels(s *halDecoded, n int, at func(line, i int) byte) {
	for i := range n {
		s.pendA = append(s.pendA, 255*at(0, i))
		if s.twoLine {
			s.pendB = append(s.pendB, 255*at(1, i))
		}
	}
	s.next += uint64(n)
}

// streamedProtos are the protocols the cycle decodes its stream for, with
// the sample time the fastest stream it takes gives them, or none (a bus it
// is refused for).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func streamedProtos() map[int]float64 {
	names := SoftStreamNames()
	names[SerMIDI] = "midi"
	out := map[int]float64{}
	for proto, name := range names {
		sampleS := 1.0 / halDecodedBudget
		if ClockedTwoLine(proto) {
			sampleS *= 2
		}
		if feature, _, _, _ := decode.StreamTiming(name, 0); feature >= halDecodedMinSamples*sampleS {
			out[proto] = sampleS
		}
	}
	return out
}

// Whatever the bus and however fast its line, a step of the decoded stream
// decodes a bounded number of edges at a time, in bounded memory, beats the
// owner's heartbeat after each decode, and marks what it leaves out. A step
// decoded all it held at once: 2^18 samples of a 1 MHz square read as PWM
// were 130,000 frames.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240, REQ-DSO-294, REQ-DSO-415
func TestHALDecodedDenseLineBounded(t *testing.T) {
	protos := streamedProtos()
	for _, must := range []int{SerPWM, SerMiller, SerQuad, SerOneWire, SerModbus, SerMorse} {
		if protos[must] == 0 {
			t.Fatalf("protocol %d is not tried", must)
		}
	}
	for _, proto := range slices.Sorted(maps.Keys(protos)) {
		name, _ := decodedName(proto)
		for _, run := range []int{1, 3} {
			c, st, seen := boundsRig(t, proto, 0, protos[proto])
			s := &c.dec
			for step := 0; step < 2 && s.active; step++ {
				// a push's worth and what the wait for its last block brought
				n := halDecodedPushMax + int(0.05/s.sampleS)
				queueLevels(s, n, func(line, i int) byte { return byte((i + line*(run+1)/2) / run & 1) })
				beats, decodes := c.Beats(), seen.decodes
				c.decodedPush(false)
				if got := c.Beats() - beats; got < uint64(seen.decodes-decodes) || s.active && got < uint64(min(n/run, boundStepEdges)/boundPieceEdges) {
					t.Errorf("%s, an edge in %d samples: %d heartbeats for %d edges in %d decodes", name, run, got, n/run, seen.decodes-decodes)
				}
				if got := seen.decodes - decodes; got > boundStepEdges/boundPieceEdges+1 {
					t.Errorf("%s, an edge in %d samples: %d decodes in a step", name, run, got)
				}
			}
			if seen.edges > boundWindowEdges {
				t.Errorf("%s, an edge in %d samples: a decode of %d edges, want at most %d", name, run, seen.edges, boundWindowEdges)
			}
			if seen.bytes > boundDecodeBytes {
				t.Errorf("%s, an edge in %d samples: a decode allocated %d KB", name, run, seen.bytes>>10)
			}
			if len(s.events) > boundEvents {
				t.Errorf("%s: %d events queued", name, len(s.events))
			}
			if s.active == (s.err != nil) || s.active == (st.stops > 0) {
				t.Errorf("%s: active %v, stopped %d times, reason %v", name, s.active, st.stops, s.err)
			}
		}
	}
}

// A PWM line 200 times the rate its stream was planned for overflows the
// transcript of a reader that does not read: the stream ends with its last
// event a loss, the reader is told why, and nothing more is decoded.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240, REQ-DSO-294, REQ-DSO-415
func TestHALDecodedOverflowEndsStream(t *testing.T) {
	c, st, seen := boundsRig(t, SerPWM, 1000, 1e-6)
	s := &c.dec
	square := func(_, i int) byte { return byte(i * 2 / 5 & 1) } // 200 kHz at 1 MSa/s
	for step := 0; step < 8 && s.active; step++ {
		queueLevels(s, halDecodedPushMax, square)
		c.decodedPush(false)
	}
	if s.active || st.stops != 1 {
		t.Fatalf("the stream goes on (%d stops) with its transcript overflowed: %v", st.stops, s.err)
	}
	if seen.edges > 3*boundPieceEdges {
		t.Errorf("a decode of %d edges", seen.edges)
	}
	if _, _, _, err := c.DecodedStatus(1); err == nil {
		t.Error("no reason for the reader")
	}
	buf := make([]decodedlines.Event, boundEvents+1)
	n, err := c.ReadDecoded(1, buf)
	if err != nil || n != boundEvents || buf[n-1].Kind != decodedlines.EventLoss || buf[n-1].Count == 0 {
		t.Errorf("%d events, %v, the last %+v; want %d and a loss last", n, err, buf[max(n, 1)-1], boundEvents)
	}
	decodes := seen.decodes
	c.decodedPush(true)
	if seen.decodes != decodes {
		t.Error("decoded on after the transcript's end")
	}
}

// A line too fast for the bus is left out with a loss in the transcript and
// a word in the mode, and the bus that comes back on it is read again.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240, REQ-DSO-415
func TestHALDecodedDenseLineMarked(t *testing.T) {
	const sampleS = 5e-6
	bus, err := synth.Make(synth.Spec{Proto: "modbus"}, 1/sampleS)
	if err != nil {
		t.Fatal(err)
	}
	bits := bus.Lines[0].Bits
	c, _, _ := boundsRig(t, SerModbus, 19200, sampleS)
	s := &c.dec
	data := func() (n int) {
		for _, ev := range s.events {
			if ev.Kind == decodedlines.EventData {
				n++
			}
		}
		return n
	}
	queueLevels(s, halDecodedPushMax, func(_, i int) byte { return byte(i & 1) })
	c.decodedPush(false)
	losses, lost := 0, 0
	for _, ev := range s.events {
		if ev.Kind == decodedlines.EventLoss {
			losses++
			lost += int(ev.Count)
		}
	}
	if losses == 0 || !s.active {
		t.Fatalf("%d losses marked, active %v (%v)", losses, s.active, s.err)
	}
	if lost <= losses || lost > halDecodedPushMax {
		t.Errorf("%d samples lost of %d, in %d places", lost, halDecodedPushMax, losses)
	}
	if mode := c.DecodedMode(); len(mode) < len(halDecodedDense) || mode[len(mode)-len(halDecodedDense):] != halDecodedDense {
		t.Errorf("mode %q does not say that parts are left out", mode)
	}
	before, gap := data(), 3*int(s.quiet/sampleS)
	queueLevels(s, 2*gap+len(bits), func(_, i int) byte {
		if i -= gap; i >= 0 && i < len(bits) {
			return bits[i]
		}
		return 1
	})
	c.decodedPush(false)
	if data()-before < 4 {
		t.Errorf("%d units read of the bus after the fast line", data()-before)
	}
}

// Every streamed bus, clean and with pauses, at four samples to its
// shortest feature (the least the stream takes is three and a half), gives
// the events the decoder gives fed without bounds, and nothing is left out:
// the bounds are past anything a bus holds.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240, REQ-DSO-415
func TestHALDecodedCleanStreamsUnchanged(t *testing.T) {
	names := SoftStreamNames()
	names[SerMIDI] = "midi"
	// What these decoders hand out depends on where any push ends, bounds or
	// none: a WS281x bit and an S/PDIF subframe still open at a push's end, an
	// EM4100 code's last repeat before a pause. They are compared fed the
	// same pieces.
	chunked := map[int]bool{SerWS281x: true, SerSPDIF: true, SerEM4100: true}
	split, units := 0, 0
	for _, proto := range slices.Sorted(maps.Keys(names)) {
		name := names[proto]
		feature, longest, quiet, _ := decode.StreamTiming(name, 0)
		sampleS := feature / 4
		bus, err := synth.Make(synth.Spec{Proto: name}, 1/sampleS)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		pause := int(2.5 * quiet / sampleS)
		period := len(bus.Lines[0].Bits) + pause
		level := func(line, i int) byte {
			bits := bus.Lines[min(line, len(bus.Lines)-1)].Bits
			return bits[min(i%period, len(bits)-1)]
		}
		c, _, seen := boundsRig(t, proto, 0, sampleS)
		s := &c.dec
		// the same stream's decoder, without the bounds
		plain := &halDecoded{epoch: s.epoch, trig: s.trig, mask: s.mask, sampleS: sampleS, quiet: quiet, p: s.p}
		plain.dec = decode.NewStreamDecoder(func(a, b []uint8) decode.Result {
			d, _ := LookupSerialDecoder(proto)
			return d.Decode(a, b, sampleS, s.p)
		}, int(quiet/sampleS), int((longest+quiet)/sampleS))
		plain.dec.SetSubframes(name == "spdif")
		plain.dec.SetLead(int(decode.StreamLead(name, 0) / sampleS))
		total := min(max(3*period, 1<<19), 1<<22)
		for at := 0; at < total; at += halDecodedPushMax {
			queueLevels(s, halDecodedPushMax, func(line, i int) byte { return level(line, at+i) })
			var b []uint8
			if s.twoLine {
				b = s.pendB
			}
			a := s.pendA
			for len(a) > 0 {
				n := len(a)
				if chunked[proto] {
					n, _ = plain.piece(a, b)
				}
				var bn []uint8
				if b != nil {
					bn, b = b[:n], b[n:]
				}
				plain.emit(plain.dec.Push(a[:n], bn))
				a = a[n:]
			}
			c.decodedPush(false)
		}
		if seen.decodes > (total+halDecodedPushMax-1)/halDecodedPushMax {
			split++
		}
		if len(plain.events) > 0 {
			units++
		}
		if !slices.Equal(s.events, plain.events) || s.err != nil {
			t.Errorf("%s at %.3g us: %d events, %d without the bounds (%v)", name, sampleS*1e6, len(s.events), len(plain.events), s.err)
		}
	}
	if split < 3 || units < 35 {
		t.Errorf("%d buses decoded in more pieces, %d read at all", split, units)
	}
}

// edgesCut counts what the decoders' slicer finds at least, and cuts before
// the edge past the most.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240, REQ-DSO-415
func TestEdgesCut(t *testing.T) {
	line := []uint8{100, 127, 129, 131, 200, 129, 127, 60, 60, 250}
	for _, tc := range []struct{ most, end, edges int }{{9, 10, 3}, {3, 10, 3}, {2, 9, 2}, {1, 7, 1}, {0, 3, 0}} {
		if end, edges := edgesCut(line, 128, tc.most); end != tc.end || edges != tc.edges {
			t.Errorf("at most %d: %d edges to %d, want %d to %d", tc.most, edges, end, tc.edges, tc.end)
		}
	}
	if end, edges := edgesCut(line, 300, 4); end != len(line) || edges != 0 {
		t.Errorf("a threshold past the codes: %d edges to %d", edges, end)
	}
}

// BenchmarkHALDecodedPiece decodes steps of lines far too fast for their
// stream, and of a clean one, and states what a piece costs: on the scope,
// cross-compiled (GOOS=linux GOARCH=arm64 go test -c), its CPU time against
// the supervisor's three seconds.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func BenchmarkHALDecodedPiece(b *testing.B) {
	for _, bc := range []struct {
		name  string
		proto int
		run   int
	}{{"pwm", SerPWM, 3}, {"miller", SerMiller, 3}, {"quad", SerQuad, 1}, {"onewire", SerOneWire, 1}, {"morse", SerMorse, 3}, {"dht", SerDHT, 64}} {
		b.Run(bc.name, func(b *testing.B) {
			c, _, _ := boundsRig(b, bc.proto, 0, streamedProtos()[bc.proto])
			s := &c.dec
			c.cfg.Logf = func(string, ...any) {}
			beats := c.Beats()
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				s.active, s.running, s.done, s.err, s.events = true, true, false, nil, s.events[:0]
				queueLevels(s, halDecodedPushMax, func(line, i int) byte { return byte((i + line*(bc.run+1)/2) / bc.run & 1) })
				b.StartTimer()
				c.decodedPush(false)
			}
			pieces := float64(c.Beats() - beats)
			b.ReportMetric(float64(b.Elapsed().Microseconds())/pieces, "us/piece")
			b.ReportMetric(pieces/float64(b.N), "pieces/op")
		})
	}
}

// A stop value whose frame the full event queue cut off is no hit: the
// transcript ends in the overflow, and says so.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func TestAValuePastTheOverflowIsNoHit(t *testing.T) {
	for _, room := range []int{0, 1, 10} {
		s := &halDecoded{epoch: 1, trig: StreamOnValue, value: 0x55, mask: 0xff, sampleS: 1e-6}
		s.events = make([]decodedlines.Event, halDecodedEventsMax-room)
		hit := s.emit([]decode.StreamFrame{{I0: 0, I1: 10, Spans: []decode.StreamSpan{{Kind: SpanData, I0: 0, I1: 10, Val: 0x55}}}})
		if want := room == 10; hit != want || s.hit != want || (s.err == nil) != want {
			t.Errorf("room for %d events: hit %v %v, %v", room, hit, s.hit, s.err)
		}
	}
}

// A stop nobody waits for any more ends the stream it was asked of, not the one
// started after it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func TestHALDecodedStopIsOfItsStream(t *testing.T) {
	for _, again := range []bool{false, true} {
		c, st, _ := boundsRig(t, SerMIDI, 31250, 1e-6)
		s := &c.dec
		given, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, _, err := c.FreezeDecoded(given, 1); err == nil {
			t.Fatal("the stop was answered with no owner")
		}
		if again {
			s.epoch = 2 // the next stream, begun before the stop was seen
		}
		ctx, end := context.WithTimeout(context.Background(), 50*time.Millisecond)
		c.decodedStep(ctx)
		end()
		if s.active != again || (st.stops == 0) != again || s.stopReq || s.stopped != nil {
			t.Errorf("started again %v: active %v, %d stops, asked still %v", again, s.active, st.stops, s.stopReq)
		}
	}
}
