// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/siggen"
)

// busRecord is bus's lines sampled every dt from t0, the board's receiver
// having fired at time fired.
func busRecord(t *testing.T, bank *siggen.Bank, t0, dt, fired float64, n int) *sample.Frame {
	t.Helper()
	f := &sample.Frame{SampleS: dt, CaptureS: 1e-7, TriggerAt: (fired - t0) / dt}
	for ch := range 2 {
		c := make([]uint8, n)
		for i := range c {
			c[i] = 60
			if bank.Signal(ch).V(t0+float64(i)*dt) > 1.65 {
				c[i] = 200
			}
		}
		f.Traces = append(f.Traces, sample.Trace{Ch: ch, Codes8: c, Valid: n, Format: sample.Format8, Scale: sample.Scale{Zero: 128, PerCode: .04}, CodesPerDiv: 25})
	}
	f.SetLen(n)
	f.Status.Triggered = true
	f.Status.Record = hal.RecordID{Seq: 7}
	return f
}

// The whole stopped record has its trigger where the live picture of it had
// it, for every bus the generator makes, on a match and on any frame's
// start, whether the record is as fine as the picture or finer, and when its
// samples decode to nothing (the envelope of a long record). The SPI capture
// jumped 35 us on every Stop.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-008
func TestStoppedRecordTriggersWhereThePictureDid(t *testing.T) {
	data := map[string]string{"data": "48692055"}
	start := []PatternElem{{Kind: PatternStart}, {Kind: PatternData}}
	for _, x := range []struct {
		bus siggen.Bus
		p   SerialParams
	}{
		{siggen.Bus{Kind: "spi", Lines: map[string]int{"clk": 0, "mosi": 1}, Rate: 2e5}, SerialParams{Proto: SerSPI, ChB: 1, MSB: true}},
		{siggen.Bus{Kind: "i2c", Lines: map[string]int{"scl": 0, "sda": 1}, Rate: 1e5}, SerialParams{Proto: SerI2C, ChB: 1}},
		{siggen.Bus{Kind: "uart", Lines: map[string]int{"tx": 0}, Rate: 115200}, SerialParams{Proto: SerUART, Baud: 115200, Bits: 8, Parity: ParityNone}},
		{siggen.Bus{Kind: "lin", Lines: map[string]int{"bus": 0}, Rate: 19200}, SerialParams{Proto: SerLIN, Baud: 19200}},
		{siggen.Bus{Kind: "can", Lines: map[string]int{"tx": 0}, Rate: 5e5}, SerialParams{Proto: SerCAN, Baud: 500000}},
		{siggen.Bus{Kind: "manchester", Lines: map[string]int{"tx": 0}, Rate: 1e5}, SerialParams{Proto: SerManchester, Baud: 100000, Bits: 8, MSB: true, IEEE: true}},
	} {
		t.Run(x.bus.Kind, func(t *testing.T) {
			x.bus.Vpp, x.bus.Offset, x.bus.Opts = 3.3, 1.65, data
			bank := siggen.NewBank(2)
			if err := bank.SetBus(x.bus); err != nil {
				t.Fatal(err)
			}
			bit := 1 / x.bus.Rate
			dt := bit / 20
			n := 4000 // two hundred bits
			x.p.Addr, x.p.RW = -1, 2
			// where a frame's first unit ends: the receiver fires there
			d, _ := LookupSerialDecoder(x.p.Proto)
			look := busRecord(t, bank, 0, dt, 0, 2*n)
			var ends []float64
			for _, sp := range d.Decode(look.Traces[0].Codes8, look.Traces[1].Codes8, dt, x.p).Spans {
				if sp.Kind == SpanData && float64(sp.I0)*dt > 80*bit {
					ends = append(ends, float64(sp.I1)*dt)
				}
			}
			if len(ends) == 0 {
				t.Fatal("the generated bus does not decode")
			}
			fired := ends[0]
			for _, pattern := range [][]PatternElem{start, {{Kind: PatternData, Value: 0x48, Mask: 0xff}}} {
				s := loopState(hal.Auto)
				s.SerialMode, s.Serial = SerialTrigger, x.p
				s.Serial.Pattern = pattern
				_, c := NewHALLoop(HALConfig{Board: endBoard{newWholeBoard(false)}, Instrument: instrument.New(s, nil)})
				c.cur, c.gate = s, &c.gates[0]
				live := busRecord(t, bank, fired-100*bit, dt, fired, n)
				at := live.TriggerAt
				c.placeTrigger(live, false, false)
				by := (live.TriggerAt - at) * dt
				if pattern[0].Kind == PatternStart && !(by < -bit) {
					t.Fatalf("the picture's trigger moved %g bits", by/bit)
				}
				for _, fine := range []float64{1, 2} {
					whole := busRecord(t, bank, fired-120*bit, dt/fine, fired, int(5000*fine))
					hw := whole.TriggerAt
					c.hold(whole)
					if got := (whole.TriggerAt - hw) * whole.SampleS; math.Abs(got-by) > 1.5*dt {
						t.Errorf("pattern %v, %g x as fine: the stopped record's trigger moved %g bits, the picture's %g", pattern, fine, got/bit, by/bit)
					}
				}
				flat := busRecord(t, bank, fired-120*bit, dt, fired, 5000)
				flat.Content = sample.PeakPairs // unordered: it is not decoded
				hw := flat.TriggerAt
				c.hold(flat)
				if got := (flat.TriggerAt - hw) * dt; math.Abs(got-by) > 1.5*dt {
					t.Errorf("an envelope's trigger moved %g bits, the picture's %g", got/bit, by/bit)
				}
			}
		})
	}
}

// uartBoard is a board with a byte 0x90 on C1 whose receiver fires as the
// byte ends; its readout places its whole record.
type uartBoard struct{ wholeBoard }

func (b uartBoard) Trigger() hal.Trigger { return uartTrigger{endTrigger{b.wholeBoard.Trigger()}} }
func (b uartBoard) Readout() hal.Readout { return uartReadout{wholeReadout{b.Board.Readout()}} }

type uartTrigger struct{ endTrigger }

func (u uartTrigger) Program(s hal.TriggerSpec) error {
	s.Stages = append([]hal.TrigStage(nil), s.Stages...)
	for i := range s.Stages {
		if st := &s.Stages[i]; st.Node == hal.NodeProtocol {
			*st = hal.TrigStage{Node: hal.NodeEdge, Source: st.Source, Levels: hal.Levels{Slope: hal.Rising}}
		}
	}
	return u.endTrigger.Program(s)
}

type uartReadout struct{ wholeReadout }

func (r uartReadout) Read(ctx context.Context, req hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	err := r.wholeReadout.Read(ctx, req, dst, yield)
	for _, f := range dst {
		f.TriggerAt = float64(f.Len()) / 2 // the fake's records start at their trigger
		bit := uartBitS / f.SampleS
		for i := range f.Traces {
			tr := &f.Traces[i]
			for k := range tr.Codes8 {
				at := (float64(k)-f.TriggerAt)/bit + 9.5 // bits since the start bit; it fires in the stop bit
				b := int(math.Floor(at))
				tr.Codes8[k] = 200
				if b == 0 || b >= 1 && b <= 8 && 0x90>>(b-1)&1 == 0 {
					tr.Codes8[k] = 60
				}
			}
		}
	}
	return err
}

const uartBitS = 2e-7

// A STOP, in AUTO and in NORMAL, and a finished SINGLE show their record
// with the byte's start at the trigger, as every live picture before them.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-008
func TestStopAndSingleKeepTheMatchAtTheTrigger(t *testing.T) {
	for _, x := range []struct {
		name   string
		sweep  hal.Sweep
		single bool
	}{{"auto", hal.Auto, false}, {"normal", hal.NormalSweep, false}, {"single", hal.NormalSweep, true}} {
		t.Run(x.name, func(t *testing.T) {
			s := loopState(x.sweep)
			s.SerialMode = SerialTrigger
			s.Serial = SerialParams{Proto: SerUART, Baud: int(1 / uartBitS), Bits: 8, Parity: ParityNone, Bytes: []int{0x90}, Addr: -1, RW: 2}
			inst := instrument.New(s, nil)
			c := startLoop(uartBoard{newWholeBoard(false)}, inst)
			defer c.stop()
			// the byte's start is where the line first falls
			startOf := func(f *sample.Frame) float64 {
				for i, v := range f.Traces[0].Codes8[:f.Len()] {
					if v < 128 {
						return (float64(i) - f.TriggerAt) * f.SampleS / uartBitS
					}
				}
				return math.NaN()
			}
			placed := func(f *sample.Frame) bool { return math.Abs(startOf(f)) < .2 }
			n := 0
			for ; n < 400; n++ { // the levels are learned first
				if fs := c.waitFor(t, n+1); placed(fs[n]) {
					break
				}
			}
			if n == 400 {
				t.Fatal("no live picture has the byte at the trigger")
			}
			if x.single {
				inst.SetSingle()
			} else {
				inst.SetRunning(false)
			}
			var last *sample.Frame
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
				fs := c.waitFor(t, 1)
				if last = fs[len(fs)-1]; last.Len() == recordSpan {
					break
				}
			}
			if last.Len() != recordSpan {
				t.Fatalf("the stopped record was not shown whole: %d samples", last.Len())
			}
			if !placed(last) {
				t.Errorf("the stopped record's byte starts %g bits from the trigger", startOf(last))
			}
		})
	}
}
