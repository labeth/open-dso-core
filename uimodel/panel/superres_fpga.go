// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
)

// srStopFPGA is the fourth Stop-on mode: stack Target records in the FPGA
// stacking image (ADR-STACKING-IMAGE-SPLIT) instead of software stacking.
const srStopFPGA = 3

// srStopFPGAMatch additionally qualifies hits with the shape around the
// trigger in the current frame (ADR-STACKING-TEMPLATE-QUALIFIER).
const srStopFPGAMatch = 4

// srTargetLimits is the stop target's range for a stop mode: bits gained,
// stacks, seconds, FPGA records.
// TRLC-LINKS: REQ-DSO-140
func srTargetLimits(mode int) (lo, hi float64) {
	switch mode {
	case 0:
		return 0.5, 8
	case 1:
		return 50, 100000
	case 2:
		return 5, 3600
	}
	return 10, 1000
}

// fpgaMatchPoints is the template length taken from the current frame.
const fpgaMatchPoints = 64

// FPGA window: the stack spans fpgaWindow samples centred on each edge-locked
// hit, on the Grid ×K fine grid. Records are bounded to fpgaRecordWords because
// the FPGA rescans each record once per 32-bin tile.
const (
	fpgaWindow      = 32
	fpgaRecordWords = 65536
)

// fpgaStacker is an engine that stacks records in the FPGA.
type fpgaStacker interface {
	FPGAStack(context.Context, superres.StackRequest) (superres.StackResult, error)
}

// fpgaLevel picks the crossing level and hysteresis from the align channel of
// the current frame: mid-scale between its extremes, an eighth of the swing.
// TRLC-LINKS: REQ-DSO-141
func fpgaLevel(sig []uint8) (level, hysteresis uint8, ok bool) {
	if len(sig) < 8 {
		return 0, 0, false
	}
	lo, hi := sig[0], sig[0]
	for _, v := range sig {
		lo, hi = min(lo, v), max(hi, v)
	}
	if hi-lo < 16 {
		return 0, 0, false
	}
	return uint8((int(lo) + int(hi)) / 2), max((hi-lo)/8, 2), true //nolint:gosec // G115: the mean of two uint8
}

// srFPGARun starts an FPGA stacking session from the current settings and
// shows the result in the super-res review when it completes, or returns why it
// does not start.
// TRLC-LINKS: REQ-DSO-141
func (c *Controller) srFPGARun() error {
	fs, ok := c.eng.(fpgaStacker)
	if h, has := c.eng.(interface{ FPGAStacks() bool }); has && !h.FPGAStacks() {
		ok = false // a HAL scope over a board that stacks nothing
	}
	if !ok || c.frameFn == nil {
		return c.srRefuse("FPGA stacking unavailable")
	}
	c.mu.Lock()
	k, ch, records, busy, match := c.srK, c.srCh, int(c.srStopVal+0.5), c.srFPGABusy, c.srStopMode == srStopFPGAMatch
	c.mu.Unlock()
	if busy {
		return nil
	}
	if ch > 1 { // the stacking image's request names one of two channels (ChannelMask 3)
		return c.srRefuse("FPGA stacking takes C1 or C2")
	}
	var level, hysteresis uint8
	swing := false
	var fine []float64
	var sampleS, edgeX float64
	var taken [2]sample.Trace
	stale, pairs, st := false, false, c.eng.Snapshot()
	c.frameFn(func(f *sample.Frame) {
		if stale = f != nil && st.Running && otherCapture(&st, f); stale {
			return
		}
		if f == nil || f.Flags.Has(sample.Envelope) || f.Len() < 8 || f.Len() > len(f.Codes8(ch)) {
			return
		}
		src, q := f.Codes8(ch), f.Precision(ch)
		if level, hysteresis, swing = fpgaLevel(src[:f.Len()]); !swing {
			return
		}
		taken = srTaken(f, [2]int{ch, superres.Other(ch)}) // the review's volts are the record's, whatever is set after
		if !match {
			return
		}
		if pairs = f.Content == sample.PeakPairs; pairs {
			return
		}
		a, b, at := superres.TemplateStretch(f.Len(), f.TriggerAt)
		fine = make([]float64, b-a)
		for i := range fine {
			if len(q) >= f.Len() {
				fine[i] = float64(q[a+i]) / 256
			} else {
				fine[i] = float64(src[a+i])
			}
		}
		sampleS, edgeX = f.SampleS, at
	})
	if stale { // the crossing level would be read at the scale before
		return c.srRefuse("FPGA: still acquiring at these settings - run it again")
	}
	if !swing {
		return c.srRefuse("FPGA: no signal swing on the channel")
	}
	if pairs {
		return c.srRefuse("FPGA match: sampled frame required, not min/max pairs")
	}
	req := superres.StackRequest{Records: records, RecordWords: fpgaRecordWords, Stack: superres.StackConfig{
		Channel: uint8(ch), Level: level, Hysteresis: hysteresis, //nolint:gosec // G115: ch is 0 or 1
		PreSamples: fpgaWindow / 2, MinSeparation: fpgaWindow,
		Bins: fpgaWindow * k, Factor: k, ChannelMask: 3,
	}}
	if match {
		tpl, err := superres.BuildFPGATemplate(fine, sampleS, edgeX, float64(level), false, fpgaMatchPoints, 0)
		if err != nil {
			return c.srRefuse("FPGA match: " + err.Error())
		}
		req.Stack.Template = make([]int, len(tpl.Values))
		for i, v := range tpl.Values {
			req.Stack.Template[i] = int(v)
		}
		req.Stack.TemplateStride, req.Stack.TemplatePre, req.Stack.TemplateThreshold = tpl.Stride, tpl.Pre, tpl.Threshold
	}
	c.mu.Lock()
	if c.srStop != nil { // the software stacker yields to the FPGA session
		close(c.srStop)
		c.srStop = nil
	}
	c.srSeedGen++ // a software seed in flight is discarded
	c.srSeeding = false
	c.srClearStackLocked()
	ctx, cancel := context.WithCancel(context.Background())
	c.srFPGACancel = cancel
	c.srFPGAGen++
	generation := c.srFPGAGen
	c.srActive, c.srFPGABusy, c.srFocus = true, true, 0
	c.srStatus = fmt.Sprintf("FPGA: stacking %d records...", records)
	c.mu.Unlock()
	req.Progress = func(done, total int) { // a session runs for seconds: show it moving
		c.mu.Lock()
		if generation == c.srFPGAGen && c.srFPGABusy {
			c.srStatus = srRecordText(done, total)
		}
		c.mu.Unlock()
	}
	// The review's timebase is the one the session ran at (read here, on the
	// panel goroutine, not under c.mu in the result).
	// The engine's, not the knob index: the web sets the timebase too.
	snap := c.eng.Snapshot()
	tdiv, posFrac := snap.TdivS, snap.TrigPosFrac
	if !c.job(func() {
		defer cancel()
		defer c.failed(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if generation == c.srFPGAGen {
				c.srActive, c.srFPGABusy, c.srFPGACancel, c.srStatus = false, false, nil, "FPGA: "+errFault.Error()
			}
		})
		res, err := fs.FPGAStack(ctx, req)
		c.mu.Lock()
		defer c.mu.Unlock()
		if generation != c.srFPGAGen { // cancelled, another may run since
			return
		}
		c.srFPGABusy, c.srFPGACancel = false, nil
		if err != nil {
			c.srActive, c.srStatus = false, "FPGA: "+err.Error() // nothing is stacked, nothing to review
			return
		}
		mean, mean2 := res.Result.Mean, res.Result.Mean2
		c.srStack, c.srMean, c.srMean2, c.srTaken = res.Stack, mean, mean2, taken
		gate, screen := fpgaReviewSpan(res.Stack.N, int(req.Stack.PreSamples), tdiv, res.SampleS, posFrac)
		res.Stack.GateLo, res.Stack.GateHi = gate, gate+res.Stack.N
		c.srSpan, c.srCols = srSpan{}, res.Stack.N
		c.srWinLo, c.srWinHi, c.srPeriod = 0, screen, 0
		c.srBits, c.srFrames, c.srRejected, c.srFocus = res.Result.BitsGained, int(res.Hits), 0, 3
		reduction := 0.0
		if res.BusReads > 0 {
			reduction = float64(res.RawWords*2) / float64(res.BusReads)
		}
		c.srStatus = fmt.Sprintf("FPGA %d rec %d hits +%.1fb bus/%.0f", res.Records, res.Hits, res.Result.BitsGained, reduction)
		if len(req.Stack.Template) > 0 {
			c.srStatus += fmt.Sprintf(" rej %d", res.Rejected)
		}
	}) {
		cancel()
		c.mu.Lock()
		c.srActive, c.srFPGABusy, c.srFPGACancel, c.srStatus = false, false, nil, "FPGA: the scope has stopped"
		c.mu.Unlock()
		return errors.New("super-res: the scope has stopped")
	}
	return nil
}

// srRefuse shows why super-res does not start and returns it.
// TRLC-LINKS: REQ-DSO-141
func (c *Controller) srRefuse(why string) error {
	c.srSetStatus(why)
	return fmt.Errorf("super-res: %s", why)
}

// srRecordText is a running FPGA session's status: the record it is on
// (written for every record the session takes).
// TRLC-LINKS: REQ-DSO-141
func srRecordText(done, total int) string {
	var b [48]byte
	t := append(b[:0], "FPGA: record "...)
	t = strconv.AppendInt(t, int64(done), 10)
	t = append(t, '/')
	t = strconv.AppendInt(t, int64(total), 10)
	return string(append(t, "..."...))
}

// fpgaReviewSpan places an FPGA stack of n samples for review: one screen of
// samples at the session's timebase, with the stack's edge (pre samples into
// it) at the trigger position; it returns the stack's gate start within that
// screen. Drawing just the stack's few samples across the screen under the
// "M 100ns" label would read an 18 ns clock edge as 240 ns; off the stack the
// review is blank.
// TRLC-LINKS: REQ-DSO-141, REQ-DSO-021
func fpgaReviewSpan(n, pre int, tdiv, sampleS, posFrac float64) (gateLo, screen int) {
	if !(sampleS > 0) || !(tdiv > 0) {
		return 0, max(n, 1)
	}
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = .5
	}
	screen = max(2, int(math.Round(10*tdiv/sampleS)))
	return int(math.Round(posFrac*float64(screen))) - pre, screen
}
