// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
)

// The records of a real scope that a search reads, by signal, time/div and lease:
// DETECT_CORPUS names their folder (<signal>/<tdiv>_<record>_<n>.json and .bin, as
// GET /api/frame.bin delivers them: no lease, lease=samples, search and raw).

// corpusLeast is the share of the searches of a signal that must name its bus.
const corpusLeast = 0.95

// corpusCapture is one record of the corpus.
type corpusCapture struct {
	Signal   string  `json:"signal"`
	Protocol string  `json:"protocol"`
	Record   string  `json:"record"` // live, samples, search or raw
	Thins    int     `json:"search_thins_to"`
	Tdiv     float64 `json:"tdiv_s"`
	SampleS  float64 `json:"sample_s"`
	Win      int     `json:"win_points"`
	Decim    int     `json:"acq_decim"`
	Traces   []struct {
		Fmt struct {
			Bits, Shift, Frac uint8
			Mid               uint32
		} `json:"fmt"`
	} `json:"traces"`
	Data     string `json:"data"`
	Segments []struct {
		Ch, N, At int
		Storage   string
	} `json:"segments"`
	path  string
	codes [][]uint8
}

// frame is the capture as the panel is handed it, numbered seq.
// TRLC-LINKS: REQ-DSO-214
func (k *corpusCapture) frame(t *testing.T, seq uint64) *sample.Frame {
	t.Helper()
	if k.codes == nil {
		b, err := os.ReadFile(k.path)
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range k.Segments {
			out := make([]uint8, s.N)
			if s.Storage == "u8" {
				copy(out, b[s.At:s.At+s.N])
			} else {
				q := k.Traces[i].Fmt
				f := sample.CodeFormat{Storage: sample.U16, Bits: q.Bits, Shift: q.Shift, Frac: q.Frac, Mid: q.Mid}
				for j := range out {
					out[j] = f.Code8(uint32(b[s.At+2*j]) | uint32(b[s.At+2*j+1])<<8)
				}
			}
			k.codes = append(k.codes, out)
		}
	}
	f := &sample.Frame{WinPoints: k.Win, SampleS: k.SampleS, AcqDecim: k.Decim, Seq: seq, Content: sample.RawDecimated}
	f.Snapshot.TdivS = k.Tdiv
	f.Flags.Set(sample.Ordered, true)
	switch k.Record {
	case "live":
		f.Content = sample.PeakPairs
	case "raw":
		f.Content = sample.RawFullRate
	}
	for i, c := range k.codes {
		f.Traces = append(f.Traces, sample.Trace{Ch: k.Segments[i].Ch - 1, Codes8: c, Valid: len(c)})
	}
	return f
}

// place names the captures one look may be handed.
// TRLC-LINKS: REQ-DSO-214
func place(record string, tdiv float64) string { return record + " at " + si(tdiv, "s") + "/div" }

// corpusSignals is the corpus by signal and place.
// TRLC-LINKS: REQ-DSO-214
func corpusSignals(t *testing.T) map[string]map[string][]*corpusCapture {
	t.Helper()
	dir := os.Getenv("DETECT_CORPUS")
	if dir == "" {
		t.Skip("DETECT_CORPUS names no folder")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no captures under %s (%v)", dir, err)
	}
	out := map[string]map[string][]*corpusCapture{}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		k := &corpusCapture{}
		if json.Unmarshal(b, k) != nil || k.Data == "" {
			continue // one being written
		}
		k.path = filepath.Join(filepath.Dir(p), k.Data)
		if only := os.Getenv("DETECT_ONLY"); only != "" && !slices.Contains(strings.Split(only, ","), k.Signal) {
			continue
		}
		if out[k.Signal] == nil {
			out[k.Signal] = map[string][]*corpusCapture{}
		}
		at := place(k.Record, k.Tdiv)
		out[k.Signal][at] = append(out[k.Signal][at], k)
	}
	return out
}

// corpusEng is an engine whose captures a corpus gives: by the lease that runs.
type corpusEng struct {
	*fakeEng
	lease map[string]bool
}

// TRLC-LINKS: REQ-DSO-214
func (e *corpusEng) LeaseSampleView(d time.Duration) { e.lease["samples"] = d > 0 }

// TRLC-LINKS: REQ-DSO-214
func (e *corpusEng) LeaseSearchView(d time.Duration) { e.lease["search"] = d > 0 }

// TRLC-LINKS: REQ-DSO-214
func (e *corpusEng) LeaseRawFor(_ string, d time.Duration) { e.lease["raw"] = d > 0 }

// record is the kind of capture the leases ask for.
// TRLC-LINKS: REQ-DSO-214
func (e *corpusEng) record() string {
	for _, r := range []string{"raw", "search", "samples"} {
		if e.lease[r] {
			return r
		}
	}
	return "live"
}

// corpusRig is a scope at tdiv whose captures are drawn from one signal's; missing
// collects the places looked at that the corpus has none of.
// TRLC-LINKS: REQ-DSO-214
func corpusRig(t *testing.T, signal map[string][]*corpusCapture, tdiv float64, seed int, logf func(string, ...any)) (c *Controller, missing map[string]bool) {
	t.Helper()
	_, base, fe := newC(t)
	eng := &corpusEng{fakeEng: base, lease: map[string]bool{}}
	c = newCtl(eng, fe, testTdivs, tdiv, logf)
	c.detectSync = true
	r := rand.New(rand.NewPCG(uint64(seed), 11))
	missing = map[string]bool{}
	var shown *sample.Frame
	at, seq := "", uint64(1)
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		now := place(eng.record(), eng.Snapshot().TdivS)
		if now != at { // the next capture
			at, shown = now, nil
			seq += 2
			if of := signal[now]; len(of) > 0 {
				shown = of[r.IntN(len(of))].frame(t, seq)
			} else {
				missing[now] = true
			}
		}
		fn(shown)
	})
	c.setTdivNearest(tdiv)
	return c, missing
}

// corpusRight reports a name the signal may be given.
// TRLC-LINKS: REQ-DSO-214
func corpusRight(proto, truth string) bool {
	return proto == truth || proto == "canfd" && truth == "can" || proto == "can" && truth == "canfd"
}

// No capture of a real scope is named another bus than the one it holds, and how
// many are named is told by signal and record.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-018
func TestCorpusLooks(t *testing.T) {
	signals := corpusSignals(t)
	for _, signal := range slices.Sorted(maps.Keys(signals)) {
		t.Run(signal, func(t *testing.T) {
			c, _ := corpusRig(t, nil, 500e-6, 0, func(string, ...any) {})
			for _, at := range slices.Sorted(maps.Keys(signals[signal])) {
				if strings.HasPrefix(at, "live") {
					continue // weighed, not searched
				}
				names, truth := map[string]int{}, ""
				for i, k := range signals[signal][at] {
					truth = k.Protocol
					res := c.corpusLook(k.frame(t, uint64(i+1)), k.Thins)
					if !res.OK || res.Proto == "off" {
						names["nothing"]++
						continue
					}
					strength := []string{"by chance", "a guess", "frames", "checks"}[evidence(res)]
					names[res.Proto+" ("+strength+")"]++
					if !corpusRight(res.Proto, truth) {
						msg := fmt.Sprintf("%s: %s, %s: %.80s", filepath.Base(k.path), res.Proto, strength, res.Text)
						if evidence(res) >= evidenceFrames {
							t.Error(msg)
						} else {
							t.Log(msg) // no name without a second capture
						}
					}
				}
				t.Logf("%-28s %v", at, names)
			}
		})
	}
}

// corpusLook is the detection a look runs on f, thinned as the engine's lease asks.
// TRLC-LINKS: REQ-DSO-214
func (c *Controller) corpusLook(f *sample.Frame, thins int) decode.Result {
	f = framecalc.Thin(f, thins)
	return c.detectIn(f, c.busPair(f))
}

// A search over captures of a real scope, drawn at random, never ends on another
// bus than the one they hold, and names that one corpusLeast of the time.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestCorpusSearches(t *testing.T) {
	runs := 40
	if n, err := strconv.Atoi(os.Getenv("DETECT_RUNS")); err == nil {
		runs = n
	}
	signals := corpusSignals(t)
	for _, signal := range slices.Sorted(maps.Keys(signals)) {
		t.Run(signal, func(t *testing.T) {
			truth := ""
			for _, of := range signals[signal] {
				truth = of[0].Protocol
			}
			bus := truth != "" && truth != "none" && truth != "off"
			names, missing, whole := map[string]int{}, map[string]int{}, 0
			for seed := range runs {
				var log []string
				c, none := corpusRig(t, signals[signal], 500e-6, seed, func(f string, a ...any) { log = append(log, fmt.Sprintf(f, a...)) })
				c.searchStart()
				res, _, found, _ := c.findBus(c.detectOnScreen, func() bool { return true })
				name := "nothing"
				if found {
					name = res.Proto
				}
				if len(none) > 0 {
					name += " (captures missing)"
					for p := range none {
						missing[p]++
					}
				} else {
					whole++
				}
				names[name]++
				if found && !corpusRight(res.Proto, truth) || !found && bus && len(none) == 0 && testing.Verbose() {
					t.Logf("search %d: %s\n  %s", seed, name, strings.Join(log, "\n  "))
				}
				if found && !corpusRight(res.Proto, truth) {
					t.Errorf("search %d names %s", seed, res.Proto)
				}
			}
			t.Logf("%s: %v", signal, names)
			for _, p := range slices.Sorted(maps.Keys(missing)) {
				t.Logf("  no capture of %s (%d searches)", p, missing[p])
			}
			if right := names[truth]; bus && whole > 0 && float64(right) < math.Floor(corpusLeast*float64(whole)) {
				t.Errorf("%s named in %d of %d searches", truth, right, whole)
			}
		})
	}
}
