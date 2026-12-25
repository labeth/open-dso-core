// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// abutCases are buses whose frames follow each other without a silence a
// window could start in: characters back to back, a strip's reset that ends
// in the next frame's first bit, a held remote, a tag, subframes.
var abutCases = []struct {
	name      string // the case, and streamCases' protocol
	proto     string
	ss        float64
	frames    int
	subframes bool
	gen       func(l twoLine, i int, rng *rand.Rand)
}{
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "midi back to back", proto: "midi", ss: 4e-6, frames: 120, gen: func(l twoLine, i int, _ *rand.Rand) {
		for _, v := range []int{[]int{0x90, 0x80, 0xB0}[i%3], i & 0x7f, 0x40} {
			tlUART(l.A, v, 31250, "none", 1)
		}
		oneLine(l)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "ws281x at 100 Hz", proto: "ws281x", ss: .1e-6, frames: 12, gen: func(l twoLine, i int, _ *rand.Rand) {
		wsFrame(l.A, 800e3, []int{i, 0x92, 0x49, 0x24, 0x92, 0x49, 0x24, 0x92, 0x5A})
		l.A.Add(0, 10e-3)
		l.B.Add(0, l.A.T-l.B.T)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "ws281x with short resets", proto: "ws281x", ss: .1e-6, frames: 60, gen: func(l twoLine, i int, rng *rand.Rand) {
		wsFrame(l.A, 800e3, []int{i, rng.Intn(256), 0x5A})
		l.A.Add(0, 60e-6+rng.Float64()*60e-6)
		l.B.Add(0, l.A.T-l.B.T)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-260
	{name: "a remote's key held", proto: "rcencode", ss: 20e-6, frames: 40, gen: func(l twoLine, i int, _ *rand.Rand) {
		rcFrame2262(l.A, []int{0, 1, 2, 0, 0, 1, 1, 2, 0, 1, 0, i / 10 % 3}, 350e-6)
		l.B.Add(0, l.A.T-l.B.T)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-260
	{name: "a tag in the field", proto: "em4100", ss: 20e-6, frames: 30, gen: func(l twoLine, i int, _ *rand.Rand) {
		em4100Frame(l.A, [5]int{0x01, 0x23, 0x45, 0x67, 0x89}, 256e-6, i%7 == 3)
		oneLine(l)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "lin without a pause", proto: "lin", ss: 6e-6, frames: 40, gen: func(l twoLine, i int, rng *rand.Rand) {
		linFrame(l.A, 19200, 13, i%60, []int{i & 0xff, rng.Intn(256)}, false)
		oneLine(l)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "dmx512 without a pause", proto: "dmx512", ss: .5e-6, frames: 40, gen: func(l twoLine, i int, rng *rand.Rand) {
		dmxPacket(l.A, 100, 12, 0, []int{i & 0xff, rng.Intn(256), 0x55})
		oneLine(l)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "modbus 3.5 characters apart", proto: "modbus", ss: 6e-6, frames: 60, gen: func(l twoLine, i int, _ *rand.Rand) {
		modbusFrame(l.A, 19200, "even", 1, []int{1 + i%7, 3, 0, i & 0xff, 0, 1})
		l.A.Idle(2.2e-3)
		oneLine(l)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "ps/2 without a pause", proto: "ps2", ss: 5e-6, frames: 60, gen: func(l twoLine, i int, _ *rand.Rand) {
		ps2Frame(l, i&0xff, false, i%11 == 5, 80e-6, 200e-6)
	}},
	// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
	{name: "s/pdif", proto: "spdif", ss: 20e-9, frames: 40, subframes: true, gen: func(l twoLine, i int, _ *rand.Rand) {
		spdifStream(l.A, 48e3, i, [][2]int{{(i * 0x1357) & 0xffffff, 0xFFFFF0 - i}})
		l.B.Add(0, l.A.T-l.B.T)
	}},
}

// TestStreamFramesAcrossPushes: frames that follow each other without a
// silence come out of a stream whole and once, with the samples and texts one
// push of it all gives, wherever its pushes end: exactly at a frame's start,
// a sample beside it, inside it, or every fifth of a second as the scope's do.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
func TestStreamFramesAcrossPushes(t *testing.T) {
	for _, c := range abutCases {
		t.Run(c.name, func(t *testing.T) {
			var sc streamCase
			for _, list := range [][]streamCase{streamCases, moreStreamCases, captureCases} {
				for _, x := range list {
					if x.name == c.proto {
						sc = x
					}
				}
			}
			rng := rand.New(rand.NewSource(5))
			_, longest, quiet, _ := StreamTiming(c.proto, sc.baud)
			idle := byte(1)
			if c.proto == "ws281x" || c.proto == "rcencode" || c.proto == "spdif" {
				idle = 0
			}
			l := newTwoLine(1 / c.ss)
			l.Add(idle, idle, 1.5*quiet)
			for i := range c.frames {
				c.gen(l, i, rng)
			}
			l.Add(idle, idle, 3*quiet)
			a, b := l.A.Codes(), l.B.Codes()
			if sc.lines != 2 {
				b = nil
			}
			closeN, maxN := int(quiet/c.ss), int((longest+quiet)/c.ss)
			run := func(most int, ends []int) []string {
				d := NewStreamDecoder(func(x, y []uint8) Result { return sc.dec(x, y, c.ss) }, closeN, most)
				d.SetLead(int(StreamLead(c.proto, sc.baud) / c.ss))
				d.SetSubframes(c.subframes)
				var got []StreamFrame
				at := 0
				for _, e := range append(ends, len(a)) {
					if e = min(e, len(a)); e <= at {
						continue
					}
					var y []uint8
					if b != nil {
						y = b[at:e]
					}
					got = append(got, d.Push(a[at:e], y)...)
					at = e
				}
				var out []string
				for _, f := range append(got, d.Flush()...) {
					var s strings.Builder
					fmt.Fprintf(&s, "%d:", f.I0)
					for _, sp := range f.Spans {
						if sp.Text == "RST" { // told only where the next frame came in time
							continue
						}
						fmt.Fprintf(&s, " %s:%s@%d", sp.Kind, sp.Text, sp.I0)
					}
					out = append(out, s.String())
				}
				return out
			}
			want := run(1<<30, nil)
			if len(want) < c.frames-1 { // a strip's last reset runs to the stream's end: that frame is still open
				t.Fatalf("one push: %d frames of %d: %.300v", len(want), c.frames, want)
			}
			plans := map[string][]int{}
			for _, d := range []int{-1, 0, 1, closeN / 3} {
				k := fmt.Sprintf("at the frames' starts %+d", d)
				for _, w := range want {
					var i0 int
					_, _ = fmt.Sscanf(w, "%d:", &i0)
					plans[k] = append(plans[k], i0+d)
				}
			}
			for _, step := range []int{int(0.2 / c.ss), 2 * closeN, closeN + 7} {
				k := fmt.Sprintf("every %d", step)
				for e := step; e < len(a); e += step {
					plans[k] = append(plans[k], e)
				}
			}
			for k, ends := range plans {
				got := run(maxN, ends)
				if len(got) == len(want)+1 && len(got) == c.frames {
					got = got[:len(want)] // the strip's last frame, handed out once the line has rested for Max
				}
				bad := 0
				for i := range max(len(got), len(want)) {
					g, w := "none", "none"
					if i < len(got) {
						g = got[i]
					}
					if i < len(want) {
						w = want[i]
					}
					if g != w {
						if bad++; bad == 1 {
							t.Errorf("pushes %s: %d frames of %d, frame %d %.200s, want %.200s", k, len(got), len(want), i, g, w)
						}
					}
				}
			}
		})
	}
}
