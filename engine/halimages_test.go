package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// imageBoard is the fake with two images: the general one and a qualifier
// image whose trigger takes zones; its converters are checked when the
// test says so.
type imageBoard struct {
	*halfake.Board
	im *fakeImages
}

type fakeImages struct {
	mu       sync.Mutex
	current  string
	loads    []string
	fail     string // a feature whose load fails
	dead     bool   // every load fails, and leaves the FPGA without an image
	zones    [][]hal.Zone
	deadArms int // the captures armed since a load found it dead
	due      bool
	checks   int
	reloaded bool
	pulses   int // pulse triggers programmed on the qualifier image
}

func newImageBoard() imageBoard {
	return imageBoard{Board: halfake.New(halfake.Config{}), im: &fakeImages{current: "general"}}
}

func (b imageBoard) Images() (hal.Images, bool) { return b.im, true }
func (b imageBoard) Acquirer() hal.Acquirer     { return imageAcquirer{b.Board.Acquirer(), b.im} }
func (b imageBoard) Trigger() hal.Trigger       { return zoneTrigger{b.Board.Trigger(), b.im} }
func (b imageBoard) Platform() hal.Platform     { return checkedPlatform{b.Board.Platform(), b.im} }

// imageAcquirer arms nothing on an FPGA without an image.
type imageAcquirer struct {
	hal.Acquirer
	im *fakeImages
}

func (a imageAcquirer) Arm() error {
	a.im.mu.Lock()
	dead := a.im.dead
	if dead && len(a.im.loads) > 0 {
		a.im.deadArms++
	}
	a.im.mu.Unlock()
	if dead {
		return errors.New("no answer")
	}
	return a.Acquirer.Arm()
}

func (im *fakeImages) Provides() []hal.ImageSet {
	return []hal.ImageSet{{Name: "general", Features: []string{"general"}}, {Name: "qualifier", Features: []string{"qualify"}}}
}

func (im *fakeImages) Current() hal.ImageSet {
	im.mu.Lock()
	defer im.mu.Unlock()
	return hal.ImageSet{Name: im.current, Features: []string{im.current}}
}

func (im *fakeImages) Load(_ context.Context, f []string) error {
	im.mu.Lock()
	defer im.mu.Unlock()
	want := "general"
	if len(f) > 0 {
		want = f[0]
	}
	im.loads = append(im.loads, want)
	if im.dead || want == im.fail {
		return errors.New("the load failed")
	}
	im.current = want
	return nil
}

func (im *fakeImages) Choose(t hal.TriggerSpec, keep bool) []string {
	im.mu.Lock()
	defer im.mu.Unlock()
	if len(t.Stages) > 0 && (len(t.Stages[0].Zones) > 0 || t.Stages[0].Node == hal.NodePulse) || keep && im.current == "qualify" {
		return []string{"qualify"}
	}
	return []string{"general"}
}

func (im *fakeImages) loaded() []string {
	im.mu.Lock()
	defer im.mu.Unlock()
	return slices.Clone(im.loads)
}

type zoneTrigger struct {
	hal.Trigger
	im *fakeImages
}

func (t zoneTrigger) Program(s hal.TriggerSpec) error {
	if len(s.Stages) == 1 && s.Stages[0].Node == hal.NodePulse {
		t.im.mu.Lock()
		on := t.im.current == "qualify"
		if on {
			t.im.pulses++
		}
		t.im.mu.Unlock()
		if !on {
			return hal.Refuse("pulse trigger", "this image has no pulse trigger")
		}
	}
	if len(s.Stages) == 1 && len(s.Stages[0].Zones) > 0 {
		t.im.mu.Lock()
		on := t.im.current == "qualify"
		if on {
			t.im.zones = append(t.im.zones, slices.Clone(s.Stages[0].Zones))
		}
		t.im.mu.Unlock()
		if !on {
			return hal.Refuse("zone trigger", "this image has no zone trigger")
		}
		s.Stages = []hal.TrigStage{s.Stages[0]}
		s.Stages[0].Zones = nil
	}
	return t.Trigger.Program(s)
}

type checkedPlatform struct {
	hal.Platform
	im *fakeImages
}

func (p checkedPlatform) CheckDue() bool {
	p.im.mu.Lock()
	defer p.im.mu.Unlock()
	return p.im.due
}

func (p checkedPlatform) CheckConverters(context.Context) bool {
	p.im.mu.Lock()
	defer p.im.mu.Unlock()
	p.im.due = false
	p.im.checks++
	return p.im.reloaded
}

// waitUntil polls cond for up to 5 s.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

// Zones armed in the instrument state run on the image the board chooses
// for them: loaded between acquisitions, the trigger programmed with the
// zones in volts after, and the general image again once they are off.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-014
func TestHALZonesLoadTheirImage(t *testing.T) {
	b := newImageBoard()
	inst := instrument.New(instrument.State{
		Channels: []hal.Channel{{On: true, VoltsDiv: 1}, {VoltsDiv: 1}}, TimeDivS: 1e-6, Running: true, Sweep: hal.Auto,
	}, nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 1)
	inst.SetZones([]instrument.Zone{{DtLoS: -1e-6, DtHiS: 1e-6, VLo: -1, VHi: 1}})
	inst.SetZoneMode(instrument.ZoneTrigger)
	waitUntil(t, "the zones on the qualifier image", func() bool { return inst.Snapshot().ZoneBackend == "hardware" })
	if got := b.im.loaded(); !slices.Equal(got, []string{"qualify"}) {
		t.Fatalf("loads %v", got)
	}
	b.im.mu.Lock()
	z := b.im.zones[len(b.im.zones)-1]
	b.im.mu.Unlock()
	if len(z) != 1 || z[0].Low != -1 || z[0].High != 1 || z[0].FromS != -1e-6 {
		t.Fatalf("zones %+v", z)
	}
	if st := inst.Snapshot(); st.Image != "qualify" || st.ZoneMode != 1 || st.ZoneCount != 1 {
		t.Fatalf("stats %+v", st)
	}
	inst.SetZoneMode(instrument.ZoneOff)
	waitUntil(t, "back on the general image", func() bool { return b.im.Current().Name == "general" })
	if st := inst.Snapshot(); st.ZoneBackend != "" {
		t.Fatalf("zone backend %q with the zones off", st.ZoneBackend)
	}
}

// A pulse trigger chosen on the general image, as a restored setup has it
// (not placed on a learned swing), loads the qualifier image it runs on,
// the edge pacing captures meanwhile, and is programmed there: the general
// image's refusal of it never undoes the choice, with zones armed or not.
// TRLC-LINKS: REQ-DSO-011
func TestHALPulseLoadsItsImage(t *testing.T) {
	for _, zones := range []bool{false, true} {
		t.Run(fmt.Sprintf("zones %v", zones), func(t *testing.T) { pulseLoadsItsImage(t, zones) })
	}
}

func pulseLoadsItsImage(t *testing.T, zones bool) {
	t.Helper()
	b := newImageBoard()
	inst := instrument.New(instrument.State{
		Channels: []hal.Channel{{On: true, VoltsDiv: 1}, {VoltsDiv: 1}}, TimeDivS: 1e-6, Running: true, Sweep: hal.Auto,
	}, nil)
	c := &collector{done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	var refused []string
	var rmu sync.Mutex
	l, _ := NewHALLoop(HALConfig{
		Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond,
		Logf: func(f string, a ...any) {
			if strings.HasPrefix(f, "settings refused") {
				rmu.Lock()
				refused = append(refused, fmt.Sprintf(f, a...))
				rmu.Unlock()
			}
		},
		Publish: func(f *sample.Frame) { c.mu.Lock(); c.frames = append(c.frames, f); c.mu.Unlock() },
	})
	go func() { l.Run(ctx); close(c.done) }()
	defer c.stop()
	c.waitFor(t, 1)
	// as a settings file restores it: the pulse trigger not placed on a
	// learned swing, programmed as it is
	if err := inst.Change(func(s *instrument.State) error {
		s.Trigger.Configs[instrument.TrigPulse].Placed = false
		s.Trigger.Type = instrument.TrigPulse
		if zones {
			s.ZoneMode, s.Zones = instrument.ZoneTrigger, []instrument.Zone{{DtHiS: 1e-6, VLo: -1, VHi: 1}}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the pulse trigger on the qualifier image", func() bool {
		b.im.mu.Lock()
		defer b.im.mu.Unlock()
		return b.im.pulses > 0
	})
	if got := b.im.loaded(); !slices.Equal(got, []string{"qualify"}) {
		t.Fatalf("loads %v", got)
	}
	if st := inst.Snapshot(); st.TrigType != int(instrument.TrigPulse) || st.Image != "qualify" {
		t.Fatalf("type %d on %q, want pulse on the qualifier image", st.TrigType, st.Image)
	}
	if st := inst.Snapshot(); zones != (st.ZoneBackend == "hardware") {
		t.Fatalf("zones %v run on %q", zones, st.ZoneBackend)
	}
	rmu.Lock()
	defer rmu.Unlock()
	if len(refused) != 0 {
		t.Fatalf("the general image's refusal reached the instrument: %q", refused)
	}
}

// A load that fails goes back to the base image and is not tried again
// until the choice changes: the zones say what the base image's trigger
// says of them, and the trigger runs without them.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-014, REQ-DSO-223
func TestHALImageLoadFailsOnce(t *testing.T) {
	b := newImageBoard()
	b.im.fail = "qualify"
	inst := instrument.New(instrument.State{
		Channels: []hal.Channel{{On: true, VoltsDiv: 1}, {VoltsDiv: 1}}, TimeDivS: 1e-6, Running: true, Sweep: hal.Auto,
		ZoneMode: instrument.ZoneTrigger, Zones: []instrument.Zone{{DtHiS: 1e-6, VLo: -1, VHi: 1}},
	}, nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 3)
	if got := b.im.loaded(); !slices.Equal(got, []string{"qualify", "general"}) {
		t.Fatalf("loads %v", got)
	}
	if be := inst.Snapshot().ZoneBackend; !strings.Contains(be, "no zone trigger") {
		t.Fatalf("zone backend %q", be)
	}
}

// The board's periodic converter check runs between acquisitions while the
// run captures; a recovery that loaded the image again commits the state
// again.
// TRLC-LINKS: REQ-DSO-231
func TestHALConverterCheck(t *testing.T) {
	b := newImageBoard()
	inst := instrument.New(instrument.State{
		Channels: []hal.Channel{{On: true, VoltsDiv: 1}, {VoltsDiv: 1}}, TimeDivS: 1e-6, Running: true, Sweep: hal.Auto,
	}, nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 1)
	b.im.mu.Lock()
	b.im.due, b.im.reloaded = true, true
	b.im.mu.Unlock()
	waitUntil(t, "a check", func() bool {
		b.im.mu.Lock()
		defer b.im.mu.Unlock()
		return b.im.checks == 1
	})
	n := len(c.waitFor(t, 1))
	c.waitFor(t, n+2) // the captures go on after the recovery
}

// wholeImageBoard is imageBoard whose readout places its whole stored record,
// which a load loses.
type wholeImageBoard struct{ imageBoard }

func (b wholeImageBoard) Readout() hal.Readout { return wholeReadout{b.Board.Readout()} }

// A trigger type chosen while a SINGLE's record is shown loads its image with
// the next RUN: the record stays, and is shown again at a new setting.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestHALImageLoadKeepsTheStoppedRecord(t *testing.T) {
	b := wholeImageBoard{newImageBoard()}
	inst := instrument.New(loopState(hal.Single), nil)
	c := startLoop(b, inst)
	defer c.stop()
	if got := c.waitFor(t, 2); got[1].Len() != recordSpan {
		t.Fatalf("the stopped record has %d samples", got[1].Len())
	}
	if err := inst.SetTrigTypeOf(instrument.TrigPulse); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the trigger says what it waits for", func() bool {
		return strings.Contains(inst.Snapshot().TriggerBackend, "next RUN loads the qualifier FPGA image")
	})
	n := len(c.waitFor(t, 3))
	setVdiv(t, inst, 2)
	if got := c.waitFor(t, n+1); got[n].Len() != recordSpan {
		t.Fatalf("after the trigger type: %d samples shown, want the record's %d", got[n].Len(), recordSpan)
	}
	if got := b.im.loaded(); len(got) != 0 {
		t.Fatalf("loads %v while the record is shown", got)
	}
	inst.SetRunning(true)
	waitUntil(t, "the pulse trigger on its image", func() bool {
		b.im.mu.Lock()
		defer b.im.mu.Unlock()
		return b.im.pulses > 0
	})
	if got := b.im.loaded(); !slices.Equal(got, []string{"qualify"}) {
		t.Fatalf("loads %v", got)
	}
}

// An FPGA that takes neither the image wanted nor the base one is loaded again
// until it does, less and less often; the user is told once, and nothing is
// armed on it meanwhile.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-231
func TestHALLostImageIsLoadedAgain(t *testing.T) {
	b := newImageBoard()
	inst := instrument.New(instrument.State{
		Channels: []hal.Channel{{On: true, VoltsDiv: 1}, {VoltsDiv: 1}}, TimeDivS: 1e-6, Running: true, Sweep: hal.Auto,
	}, nil)
	var mu sync.Mutex
	var told []string
	inst.OnRefused(func(err error) { mu.Lock(); told = append(told, err.Error()); mu.Unlock() })
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 1)
	b.im.mu.Lock()
	b.im.dead = true
	b.im.mu.Unlock()
	inst.SetZones([]instrument.Zone{{DtLoS: -1e-6, DtHiS: 1e-6, VLo: -1, VHi: 1}})
	inst.SetZoneMode(instrument.ZoneTrigger)
	waitUntil(t, "a third round of loads", func() bool { return len(b.im.loaded()) >= 6 })
	b.im.mu.Lock()
	b.im.dead = false
	arms := b.im.deadArms
	b.im.mu.Unlock()
	waitUntil(t, "the zones on the qualifier image", func() bool { return inst.Snapshot().ZoneBackend == "hardware" })
	c.mu.Lock()
	n := len(c.frames)
	c.mu.Unlock()
	c.waitFor(t, n+2)
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 1 || !strings.Contains(told[0], "FPGA image") {
		t.Errorf("the user was told %q, want the FPGA image once", told)
	}
	if arms != 0 {
		t.Errorf("%d captures armed without an image", arms)
	}
	if got := inst.Snapshot().Image; got != "qualify" {
		t.Errorf("on image %q", got)
	}
}
