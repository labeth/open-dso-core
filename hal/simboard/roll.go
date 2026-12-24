package simboard

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// Roll makes the board roll at the profile's roll timebases as a scope whose
// record memory rolls does: chunks captured one after the other, the time
// between them held.
type Roll struct {
	// Frac is the fraction bits a roll sample has below the converter's
	// code: such samples are fixed-point words of 16 bits, whatever the
	// records' codes are stored in; 0: the records' codes.
	Frac uint8 `json:"frac"`
}

const (
	rollScreen = 4096                  // at most this many samples a screen
	rollChunk  = 25 * time.Millisecond // a chunk's length
	rollHeld   = 8                     // one sample in this many is the gap before a chunk
)

// rollState is the running roll stream.
type rollState struct {
	running bool
	sampleS float64
	chans   []int
	end     float64  // signal time of the newest sample's end
	next    uint64   // the next sample's number
	last    []uint32 // each channel's newest word, held over a gap
}

// rollPlan plans request r's roll: the converters' rate over a power of two,
// every channel sampled.
// TRLC-LINKS: REQ-DSO-1001
func (p planner) rollPlan(r hal.Request) (hal.Plan, error) {
	prof := p.b.profile
	if p.b.cfg.Roll == nil {
		return hal.Plan{}, hal.Refuse("roll", "the simulated board has no roll stream: slow timebases take the whole record")
	}
	if !(r.TimePerDivS > 0) || math.IsInf(r.TimePerDivS, 0) {
		return hal.Plan{}, hal.Refuse("timebase", "time/div must be positive")
	}
	rate := 0.0
	for _, rt := range prof.Rates {
		if rt.MaxChannels >= prof.Channels {
			rate = max(rate, rt.SamplesPerS)
		}
	}
	if !(rate > 0) {
		return hal.Plan{}, hal.Refuse("roll", "no sample rate holds every channel")
	}
	span, decim := r.TimePerDivS*float64(prof.Display.DivsH), 1
	for span*rate/float64(decim) > rollScreen {
		decim *= 2
	}
	r.Channels = r.Channels[:0:0]
	for ch := range prof.Channels {
		r.Channels = append(r.Channels, ch)
	}
	s := float64(decim) / rate
	win := max(int(math.Round(span/s)), 2)
	return hal.Plan{
		Request: r, Mode: hal.RollMode, SampleS: s, Depth: win, WinSamples: win, AcqDecim: decim, Segments: 1,
		Content: sample.ContentSetOf(sample.RawDecimated), Note: "roll: captured chunks, the gaps between them held",
	}, nil
}

// roller is the board's roll stream.
type roller struct{ b *Board }

// Kinds implements hal.Streamer.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) Kinds() []hal.Payload { return []hal.Payload{hal.PayloadChunks} }

// TakesCommits implements hal.CommitStreamer: each chunk is captured at the
// front end staged then.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) TakesCommits() bool { return true }

// Start implements hal.Streamer.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) Start(s hal.StreamSpec) error {
	b := r.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.staged.plan.Mode != hal.RollMode {
		return hal.Refuse("roll", "stage a roll plan first")
	}
	b.roll = rollState{running: true, sampleS: b.staged.plan.SampleS, chans: slices.Clone(s.Channels), end: b.now(), last: make([]uint32, len(s.Channels))}
	return nil
}

// Stop implements hal.Streamer.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) Stop() error {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	r.b.roll.running = false
	return nil
}

// Faults implements hal.Streamer: a simulated stream loses nothing.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) Faults() hal.StreamFaults { return hal.StreamFaults{} }

// Release implements hal.Streamer: a block's words are its own.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) Release(hal.StreamBlock) {}

// Lease implements hal.Streamer: the samples since the chunk before, once a
// chunk's time has passed.
// TRLC-LINKS: REQ-DSO-1001
func (r roller) Lease(ctx context.Context) (hal.StreamBlock, error) {
	b := r.b
	for {
		b.mu.Lock()
		ro := &b.roll
		if !ro.running {
			b.mu.Unlock()
			return hal.StreamBlock{}, hal.Refuse("roll", "the stream is stopped")
		}
		due := ro.end + max(rollChunk.Seconds(), ro.sampleS)
		now := b.now()
		if now >= due {
			blk := b.rollBlock(now)
			b.mu.Unlock()
			return blk, nil
		}
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return hal.StreamBlock{}, ctx.Err()
		case <-time.After(time.Duration((due - now) * float64(time.Second))):
		}
	}
}

// rollBlock is the chunk that ends now, after its gap. b.mu is held.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) rollBlock(now float64) hal.StreamBlock {
	ro := &b.roll
	n := max(int((now-ro.end)/ro.sampleS), 1)
	if n > 2*rollScreen { // the host slept: the view is the newest screen
		ro.end += float64(n-2*rollScreen) * ro.sampleS
		n = 2 * rollScreen
	}
	gap := 0
	if ro.next > 0 {
		gap = n / rollHeld
	}
	blk := hal.StreamBlock{Payload: hal.PayloadChunks, First: ro.next, SampleS: ro.sampleS, Held: make([]bool, n)}
	for i := range gap {
		blk.Held[i] = true
	}
	for i, ch := range ro.chans {
		c := b.staged.channels[ch]
		v := b.viewOf(ch, c)
		v.rep = b.rep
		cd := b.coderOf(c)
		frac := b.cfg.Roll.Frac
		cd.f = rollFormat(cd.f, frac)
		one := float64(uint32(1) << frac)
		cd.zero, cd.perCode, cd.min, cd.max = float64(cd.f.Mid), cd.perCode/one, float64(cd.f.Min), float64(cd.f.Max)
		t0 := ro.end + float64(gap)*ro.sampleS
		vs := make([]float64, n-gap)
		for k := range vs {
			vs[k] = v.volts(t0 + float64(k)*ro.sampleS)
		}
		b.bandLimit(vs, v, t0, ro.sampleS)
		put := func(w uint32) {
			if cd.f.Storage == sample.U16 {
				blk.Words = append(blk.Words, uint16(w)) //nolint:gosec // G115: clipped to the format's range
			} else {
				blk.Bytes = append(blk.Bytes, uint8(w)) //nolint:gosec // G115: clipped to the format's range
			}
		}
		for range gap {
			put(ro.last[i])
		}
		for _, x := range vs {
			ro.last[i] = cd.word(x)
			put(ro.last[i])
		}
		blk.Formats = append(blk.Formats, cd.f)
		blk.Scales = append(blk.Scales, sample.Scale{Zero: cd.zero, PerCode: cd.perCode, OffsetV: cd.offsetV})
	}
	ro.next += uint64(n)
	ro.end += float64(n) * ro.sampleS
	return blk
}

// rollFormat is format f with frac fraction bits more, in 16-bit words.
// TRLC-LINKS: REQ-DSO-1001
func rollFormat(f sample.CodeFormat, frac uint8) sample.CodeFormat {
	if frac == 0 {
		return f
	}
	f.Storage, f.Frac = sample.U16, f.Frac+frac
	f.Min, f.Max, f.Mid = f.Min<<frac, f.Max<<frac|(1<<frac-1), f.Mid<<frac
	return f
}
