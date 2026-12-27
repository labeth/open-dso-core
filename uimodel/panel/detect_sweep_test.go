// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/siggen"
)

// sweepScope is a scope as a bus search meets it: the samples of a decimated
// look's screen at the most, and the converters' rate.
type sweepScope struct {
	name    string
	samples int
	rate    float64
}

var sweepScopes = []sweepScope{{"cml", 8192, 500e6}, {"dl", 16384, 500e6}, {"800", 20480, 1e9}}

// sweepTdivs are the timebases AUTO in Bus looks at.
var sweepTdivs = []float64{1e-6, 5e-6, 10e-6, 20e-6, 50e-6, 100e-6, 200e-6, 500e-6, 1e-3, 5e-3, 20e-3, 50e-3}

// sweepBeside is what the channel beside a one-line bus holds.
var sweepBeside = []string{"idle", "sine", "triangle", "noise"}

// edgeWave is a periodic wave of level steps with its integral at each step,
// so that a decimated sample, the mean of what the converter saw in it, costs
// no more than a sample.
type edgeWave struct {
	synth.Wave
	sum []float64 // the integral from 0 to T[i]
	all float64   // over a period
}

// TRLC-LINKS: REQ-DSO-214
func newEdgeWave(w synth.Wave) *edgeWave {
	e := &edgeWave{Wave: w, sum: make([]float64, len(w.T))}
	for i := range w.T {
		end := w.Period
		if i+1 < len(w.T) {
			end = w.T[i+1]
		}
		e.sum[i] = e.all
		e.all += w.L[i] * (end - w.T[i])
	}
	return e
}

// integral is the wave's from 0 to t, and the step t is in.
// TRLC-LINKS: REQ-DSO-214
func (e *edgeWave) integral(t float64) float64 {
	k := math.Floor(t / e.Period)
	t -= k * e.Period
	i, ok := slices.BinarySearch(e.T, t)
	if !ok {
		i--
	}
	i = max(i, 0)
	return k*e.all + e.sum[i] + e.L[i]*(t-e.T[i])
}

// mean is n samples dt apart from t0 on, each the wave's mean over its own dt
// and rise at the least.
// TRLC-LINKS: REQ-DSO-214
func (e *edgeWave) mean(t0, dt, rise float64, n int) []float64 {
	out := make([]float64, n)
	w := max(dt, rise)
	for i := range out {
		t := t0 + float64(i)*dt
		out[i] = (e.integral(t+w) - e.integral(t)) / w
	}
	return out
}

// extremes is the wave's peak-detect envelope: n ordered pairs of dt each.
// TRLC-LINKS: REQ-DSO-214
func (e *edgeWave) extremes(t0, dt float64, n int) []float64 {
	out := make([]float64, 0, 2*n)
	for i := range n {
		t := t0 + float64(i)*dt
		first := e.At(t)
		lo, hi := first, first
		at := t - math.Floor(t/e.Period)*e.Period
		j, _ := slices.BinarySearch(e.T, at)
		for k := range len(e.T) + 1 { // the steps within dt of at
			idx := (j + k) % len(e.T)
			when := e.T[idx] - at + e.Period*float64((j+k)/len(e.T))
			if when >= dt {
				break
			}
			lo, hi = min(lo, e.L[idx]), max(hi, e.L[idx])
		}
		if first-lo <= hi-first {
			out = append(out, lo, hi)
		} else {
			out = append(out, hi, lo)
		}
	}
	return out
}

// analogue is a channel that carries no bus: n samples dt apart about 0.5.
// TRLC-LINKS: REQ-DSO-214
func analogue(kind string, freq, t0, dt float64, n int, r *rand.Rand) []float64 {
	out := make([]float64, n)
	for i := range out {
		_, ph := math.Modf((t0 + float64(i)*dt) * freq)
		switch kind {
		case "sine":
			out[i] = 0.5 + 0.5*math.Sin(2*math.Pi*ph)
		case "triangle":
			out[i] = math.Abs(2*ph - 1)
		case "noise":
			out[i] = 0.5 + r.NormFloat64()/6
		default:
			out[i] = 0.5
		}
	}
	return out
}

// codes are values as 8-bit codes of a trace AUTO fitted, five divisions high,
// with a converter's noise.
// TRLC-LINKS: REQ-DSO-214
func codes(v []float64, r *rand.Rand) []uint8 {
	out := make([]uint8, len(v))
	for i, x := range v {
		out[i] = uint8(max(0, min(255, math.Round(65+125*x+r.NormFloat64()))))
	}
	return out
}

// sweepPlain are the plainer buses a piece of one reads as, on the same line:
// a clock and its data are SPI until a frame shows whose they are, a biphase
// line's bits are Manchester. Counted apart from the wrong names.
var sweepPlain = map[string]string{
	"caliper": "spi", "cjtag": "spi", "maple": "spi", "mdio": "spi", "pdi": "spi", "ps2": "spi", "sdcard": "spi", "swd": "spi",
	"dali": "manchester", "em4305": "manchester", "irrc5": "manchester", "irrc6": "manchester", "qi": "manchester", "spdif": "manchester", "usbpd": "manchester",
}

// sweepPlaces is how many places of a bus's message the full sweep looks from,
// and sweepTable its recorded counts.
const (
	sweepPlaces = 200
	sweepTable  = "testdata/detect_sweep.txt"
)

// sweepCount is what the looks at one bus named.
type sweepCount struct {
	looks, named, none, weak, held, plain, off, wrong int
	names                                             map[string]int // the wrong names a search takes, with where
	offs                                              map[string]int // the bus's own name read at a rate or an SPI mode it does not have, with where
}

// sweepRate is how far off a look's bit time may be from the bus's own for its
// name to count.
const sweepRate = 0.1

// readsAs reports whether res, read from samples sampleS apart, has the bit
// time (within sweepRate) and an SPI bus's clock edge of bus as its own clean
// record decodes (cleanLook). A bus with no one rate there (a stepper's ramp)
// is held to its name alone, and a clock edge that the scope itself calls a guess
// (one byte whose data changes once) to its bit time.
// TRLC-LINKS: REQ-DSO-214
func readsAs(clean look, res decode.Result, sampleS float64) bool {
	if res.Proto == clean.res.Proto && !res.Roles.ModeGuess && spiMode(res.Src) != spiMode(clean.res.Src) {
		return false
	}
	own := clean.res.SPB * clean.sampleS
	return !clean.found || math.Abs(res.SPB*sampleS-own) <= sweepRate*own
}

// spiMode is the clock mode a detection's roles name ("CLK C1 DATA C2 mode 0
// MSB"), "" for a bus with none.
// TRLC-LINKS: REQ-DSO-214
func spiMode(src string) string {
	_, mode, _ := strings.Cut(src, "mode ")
	mode, _, _ = strings.Cut(mode, " ")
	return mode
}

// cleanLook decodes a bus's lines with no noise at the rate its decoder's
// tests read it at.
// TRLC-LINKS: REQ-DSO-214
func cleanLook(bus synth.Bus, waves []*edgeWave) look {
	var c [2][]uint8
	for ch := range c {
		c[ch] = make([]uint8, int(1.2*bus.Period*bus.NaturalSR))
		for i := range c[ch] {
			v := 0.5
			if ch < len(waves) {
				v = waves[ch].At(float64(i) / bus.NaturalSR)
			}
			c[ch][i] = uint8(65 + 125*v)
		}
	}
	res, sampleS := decode.AutodetectFast(c[0], c[1], 1/bus.NaturalSR, "hex")
	return look{res: res, sampleS: sampleS, found: res.OK}
}

// TestDetectionSweep looks at every bus of the catalog from random places of
// its message, at every timebase AUTO in Bus looks at, on each scope's records,
// a one-line bus with an idle line, a sine, a triangle and noise beside it. A
// look may name nothing (too short, too coarse) and the search goes on; the
// name of another bus that the search takes (stands) is a fault, and so is its
// own at a rate or an SPI mode it does not have (readsAs): a 1 MHz SPI bus
// whose bursts read as the clock of a 4 kHz one is not found. DETECT_SWEEP
// is the places looked from. sweepPlaces is the full sweep, whose counts are
// held against the recorded ones (sweepTable): no bus is named less often than
// it was, none held or taken for a plainer one more often. DETECT_RECORD writes
// them anew. DETECT_ONLY looks at the buses it names, and DETECT_SHARD k/n at
// every nth from the kth.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestDetectionSweep(t *testing.T) {
	places := 4
	if s := os.Getenv("DETECT_SWEEP"); s != "" {
		places, _ = strconv.Atoi(s)
	}
	only, shard := os.Getenv("DETECT_ONLY"), os.Getenv("DETECT_SHARD")
	at, of := 0, 1
	if shard != "" {
		if _, err := fmt.Sscanf(shard, "%d/%d", &at, &of); err != nil || at < 0 || at >= of {
			t.Fatalf("DETECT_SHARD is %q, not such as 0/6", shard)
		}
	}
	type key struct{ proto, scope string }
	counts := map[key]*sweepCount{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	gate := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, p := range synth.Protocols() {
		if i%of != at {
			continue
		}
		if only != "" && !slices.Contains(strings.Split(only, ","), p.Proto) {
			continue
		}
		bus, err := synth.Make(synth.Variants(p.Proto)[0], 0)
		if err != nil {
			t.Fatal(err)
		}
		waves := busWaves(bus)
		clean := cleanLook(bus, waves)
		if clean.res.Proto != bus.Proto && bus.Proto != "stepper" { // a stepper's ramp is short of a detection's steps there
			t.Errorf("%s: its clean record reads as %q (%s)", p.Proto, clean.res.Proto, clean.res.Error)
		}
		for _, sc := range sweepScopes {
			n := &sweepCount{names: map[string]int{}, offs: map[string]int{}}
			counts[key{p.Proto, sc.name}] = n
			for _, div := range sweepTdivs {
				for place := range places {
					wg.Add(1)
					gate <- struct{}{}
					go func() {
						defer func() { <-gate; wg.Done() }()
						l, beside := sweepLookOn(waves, p.Proto, sc, div, place)
						name, ok := l.res.Proto, l.found
						own := name == bus.Proto || slices.Contains(bus.Truth.Alike, name)
						where := fmt.Sprintf("at %s/div%s", si(div, "s"), strings.TrimSuffix(" beside "+beside, " beside "))
						mu.Lock()
						defer mu.Unlock()
						n.looks++
						switch {
						case !ok:
							n.none++
						case own && readsAs(clean, l.res, l.sampleS):
							n.named++
						case !stands(l):
							n.weak++
						case own:
							n.off++
							n.offs[fmt.Sprintf("%s %s", si(l.res.SPB*l.sampleS, "s")+strings.TrimSuffix(" mode "+spiMode(l.res.Src), " mode "), where)]++
						case weakFind(l.res): // the search looks on, and takes it only when nothing else is found
							n.held++
						case name == sweepPlain[bus.Proto]:
							n.plain++
						default:
							n.wrong++
							n.names[name+" "+where]++
						}
					}()
				}
			}
		}
	}
	wg.Wait()
	record := os.Getenv("DETECT_RECORD") != ""
	recorded, err := os.ReadFile(sweepTable)
	if err != nil && !record {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(recorded)) {
		if proto, _, _ := strings.Cut(line, " "); proto != "#" && !record && !slices.ContainsFunc(synth.Protocols(), func(p synth.Protocol) bool { return p.Proto == proto }) {
			t.Errorf("%s has a row of %s, which is no bus of the catalog", sweepTable, proto)
		}
	}
	var table strings.Builder
	table.WriteString("# bus scope named held plain, of the looks from 200 places (TestDetectionSweep)\n")
	for _, p := range synth.Protocols() {
		for _, sc := range sweepScopes {
			n := counts[key{p.Proto, sc.name}]
			if n == nil {
				continue
			}
			t.Logf("%-9s %-3s looks %5d named %5d none %5d weak %4d held %4d plain %4d off %4d wrong %4d  %s", p.Proto, sc.name, n.looks, n.named, n.none, n.weak, n.held, n.plain, n.off, n.wrong, mostOf(n.offs)+mostOf(n.names))
			if n.wrong > 0 {
				t.Errorf("%s on the %s: %d of %d looks name another bus", p.Proto, sc.name, n.wrong, n.looks)
			}
			if n.off > 0 {
				t.Errorf("%s on the %s: %d of %d looks name the bus at a rate it does not have", p.Proto, sc.name, n.off, n.looks)
			}
			row := fmt.Sprintf("%-10s %-3s", p.Proto, sc.name)
			now := [3]int{n.named, n.held, n.plain}
			fmt.Fprintf(&table, "%s %5d %4d %4d\n", row, now[0], now[1], now[2])
			if places != sweepPlaces || record {
				continue
			}
			var was [3]int
			_, line, ok := strings.Cut(string(recorded), "\n"+row+" ")
			if _, err := fmt.Sscan(line, &was[0], &was[1], &was[2]); !ok || err != nil {
				t.Errorf("%s on the %s is not in %s", p.Proto, sc.name, sweepTable)
			} else if now[0] < was[0] || now[1] > was[1] || now[2] > was[2] {
				t.Errorf("%s on the %s: named, held and plain %v, recorded %v", p.Proto, sc.name, now, was)
			}
		}
	}
	if record {
		if places != sweepPlaces || only != "" || shard != "" {
			t.Fatalf("the table is of every bus from %d places", sweepPlaces)
		}
		if err := os.WriteFile(sweepTable, []byte(table.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// mostOf lists the six names seen most.
// TRLC-LINKS: REQ-DSO-214
func mostOf(names map[string]int) string {
	var most []string
	for _, k := range slices.SortedFunc(maps.Keys(names), func(a, b string) int { return cmp.Or(names[b]-names[a], strings.Compare(a, b)) }) {
		most = append(most, fmt.Sprintf("%d %s", names[k], k))
	}
	return strings.Join(most[:min(len(most), 6)], "; ")
}

// busWaves are a bus's lines.
// TRLC-LINKS: REQ-DSO-214
func busWaves(bus synth.Bus) (waves []*edgeWave) {
	for _, l := range bus.Lines {
		waves = append(waves, newEdgeWave(l.Wave(bus.Period)))
	}
	return waves
}

// sweepLookOn is the sweep's look at the waves of bus proto from one of its
// places, and what the channel beside a one-line bus holds.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func sweepLookOn(waves []*edgeWave, proto string, sc sweepScope, div float64, place int) (look, string) {
	beside := ""
	if len(waves) == 1 {
		beside = sweepBeside[place%len(sweepBeside)]
	}
	r := rand.New(rand.NewPCG(uint64(place), math.Float64bits(div)+uint64(len(proto)*sc.samples)))
	return busLook(sc, div, waves, beside, r), beside
}

// busLook is a search's look at waves on scope sc at div, from a random
// place: the record's samples and the live envelope of the same screen.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func busLook(sc sweepScope, div float64, waves []*edgeWave, beside string, r *rand.Rand) look {
	const rise = 5e-9
	span := 10 * div
	n := min(sc.samples, int(span*sc.rate))
	dt := span / float64(n)
	t0 := r.Float64() * waves[0].Period
	const buckets = 1024
	var c, env [2][]uint8
	for ch := range 2 {
		if ch < len(waves) {
			c[ch] = codes(waves[ch].mean(t0, dt, rise, n), r)
			env[ch] = codes(waves[ch].extremes(t0, span/buckets, buckets), r)
			continue
		}
		f := math.Exp(r.Float64()*math.Log(300)) / span // one to 300 cycles a screen
		c[ch] = codes(analogue(beside, f, t0, dt, n, r), r)
		env[ch] = codes(analogue(beside, f, t0, span/(2*buckets), 2*buckets, r), r)
	}
	if r.IntN(2) == 1 {
		c[0], c[1], env[0], env[1] = c[1], c[0], env[1], env[0]
	}
	res, sampleS := decode.AutodetectFast(c[0], c[1], dt, "hex")
	l := look{res: res, sampleS: sampleS, found: res.OK && res.Proto != "" && res.Proto != "off", envSeen: true}
	for ch := range 2 {
		l.runs[ch] = decode.ShortestRun(c[ch])
		l.envRun[ch], l.envBusy[ch] = decode.EnvelopeRun(env[ch], span/(2*buckets))
	}
	return l
}

// An SPI bus read at four samples a clock is not an SD card's: bits misread
// there pass two CRC-7s in a row now and then, and AUTO in Bus named the bus
// after them.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestCoarseSPIIsNoSDCard(t *testing.T) {
	const samples, span, volt = 4000, 5e-3, 125 / 3.3
	b := siggen.NewBank(2)
	const bus = ",200000,3.3,1.65,data=48656c6c6f20776f,idle=97e-6,noise=0.03"
	if err := b.SetMany(map[int]string{0: "spi.mosi" + bus, 1: "spi.clk" + bus}); err != nil {
		t.Fatal(err)
	}
	v := make([]float64, samples)
	for _, place := range []int{1522, 1792, 0, 1, 2, 3} { // the first two read so, the only ones of 3000
		r := rand.New(rand.NewPCG(uint64(place), 5))
		t0 := r.Float64() * 0.01
		var c [2][]uint8
		for ch := range c {
			b.Signal(ch).Sample(v, t0, span/samples)
			c[ch] = make([]uint8, samples)
			for i, x := range v {
				c[ch][i] = uint8(min(max(65+volt*x+r.NormFloat64(), 0), 255))
			}
		}
		if res, _ := decode.AutodetectFast(c[0], c[1], span/samples, "hex"); res.Proto == "sdcard" {
			t.Errorf("place %d: an SD card, %q", place, res.Text)
		}
	}
}

// Looks of the sweep that name their bus from what the screen holds of it: a
// FlexRay frame or a PJDL packet longer than the screen, whose header checks;
// ARINC 429 words that also read as Miller; a Manchester frame of 72 bits at
// 20 samples a bit, sliced between samples, and whole. A stepper's ramp is
// not Manchester of ones and then zeros.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestLooksAtPartOfABusNameIt(t *testing.T) {
	for _, q := range []struct {
		proto, scope string
		div          float64
		place        int
	}{
		{"flexray", "cml", 1e-6, 6},
		{"flexray", "dl", 1e-6, 1},
		{"flexray", "800", 1e-6, 0},
		{"pjdl", "cml", 500e-6, 65},
		{"pjdl", "dl", 500e-6, 15},
		{"pjdl", "800", 500e-6, 14},
		{"arinc429", "800", 1e-3, 6},
		{"manchester", "cml", 10e-6, 84},
		{"manchester", "cml", 20e-6, 9},
		{"manchester", "800", 10e-6, 28},
		{"manchester", "800", 20e-6, 85},
		{"stepper", "cml", 50e-3, 100},
	} {
		bus, err := synth.Make(synth.Variants(q.proto)[0], 0)
		if err != nil {
			t.Fatal(err)
		}
		waves := busWaves(bus)
		sc := sweepScopes[slices.IndexFunc(sweepScopes, func(s sweepScope) bool { return s.name == q.scope })]
		l, _ := sweepLookOn(waves, q.proto, sc, q.div, q.place)
		if q.proto == "stepper" {
			if l.found && l.res.Proto != q.proto {
				t.Errorf("a stepper on the %s at %s/div is %s %q", q.scope, si(q.div, "s"), l.res.Proto, l.res.Text)
			}
			continue
		}
		if !l.found || l.res.Proto != q.proto || !readsAs(cleanLook(bus, waves), l.res, l.sampleS) {
			t.Errorf("%s on the %s at %s/div, place %d: %v %q %q %s", q.proto, q.scope, si(q.div, "s"), q.place, l.found, l.res.Proto, l.res.Text, l.res.Error)
		}
	}
}

// One signal on both channels - a probe on each, or a T-piece - is that signal's
// bus or none, never a clock and its data: an infrared remote's message named a
// caliper's. Every bus of one line, from places of its message, at every timebase
// AUTO in Bus looks at.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214, REQ-DSO-223
func TestOneSignalOnBothChannelsIsNoPair(t *testing.T) {
	places := 2
	if s := os.Getenv("DETECT_SWEEP"); s != "" {
		places, _ = strconv.Atoi(s)
	}
	gate := make(chan struct{}, runtime.GOMAXPROCS(0))
	for _, p := range synth.Protocols() {
		if len(p.Roles) != 1 {
			continue
		}
		bus, err := synth.Make(synth.Variants(p.Proto)[0], 0)
		if err != nil {
			t.Fatal(err)
		}
		w := busWaves(bus)
		both := []*edgeWave{w[0], w[0]}
		var mu sync.Mutex
		var wg sync.WaitGroup
		named, pairs := 0, map[string]int{}
		for _, sc := range sweepScopes {
			for _, div := range sweepTdivs {
				for place := range places {
					wg.Add(1)
					gate <- struct{}{}
					go func() {
						defer func() { <-gate; wg.Done() }()
						l, _ := sweepLookOn(both, p.Proto, sc, div, place)
						mu.Lock()
						defer mu.Unlock()
						if l.found && framecalc.TwoLine(framecalc.ProtoOf(l.res.Proto)) {
							pairs[fmt.Sprintf("%s at %s/div on the %s", l.res.Proto, si(div, "s"), sc.name)]++
						}
						if l.found && l.res.Proto == p.Proto {
							named++
						}
					}()
				}
			}
		}
		wg.Wait()
		if len(pairs) > 0 || named == 0 && p.Proto != "morse" { // a dot of 60 ms: a message is longer than these screens
			t.Errorf("%s on both channels: named %d times, a bus of two lines %v", p.Proto, named, pairs)
		}
	}
}
