// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package fanout

import (
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// makeBenchFrame constructs a 2-channel 20480-sample frame with precision words.
// TRLC-LINKS: REQ-DSO-020
func makeBenchFrame(n int) *sample.Frame {
	f := &sample.Frame{
		Content:   sample.RawFullRate,
		Flags:     sample.Precision,
		SampleS:   2e-9,
		Depth:     n,
		WinPoints: n / 2,
		TriggerAt: float64(n) / 2,
		Seq:       1,
	}
	for ch := range 2 {
		f.Traces = append(f.Traces, sample.Trace{
			Ch:            ch,
			Format:        sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
			Codes8:        make([]uint8, n),
			Precision:     make([]uint16, n),
			PrecisionFrac: 8,
			Valid:         n,
			Scale:         sample.Scale{Zero: 128, PerCode: 0.04},
			CodesPerDiv:   25,
		})
	}
	return f
}

// TRLC-LINKS: REQ-DSO-020
func BenchmarkWithFrame(b *testing.B) {
	fo := NewFrames()
	src := makeBenchFrame(20480)
	fo.copyFn(&fo.latest, src)
	fo.has = true
	b.ReportAllocs()
	var sum uint64
	for b.Loop() {
		fo.WithFrame(func(f *sample.Frame) {
			sum += f.Seq
		})
	}
	if sum == 0 {
		b.Fatal("zero")
	}
}

// TestPublishDoubleBufferConcurrent hammers publish, WithFrame, and WaitNext
// concurrently to verify double-buffering never tears frames or races.
// TRLC-LINKS: REQ-DSO-020
func TestPublishDoubleBufferConcurrent(t *testing.T) {
	fo := NewFrames()
	src := makeBenchFrame(2048)
	done := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				fo.WithFrame(func(f *sample.Frame) {
					if f == nil {
						return
					}
					want := byte(f.Seq)
					for _, b := range f.Traces[0].Codes8 {
						if b != want {
							t.Errorf("torn frame seq %d: got %d want %d", f.Seq, b, want)
							return
						}
					}
				})
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		var last uint64
		for {
			select {
			case <-done:
				return
			default:
			}
			last = fo.WaitNext(last, 5*time.Millisecond)
		}
	}()
	for seq := uint64(1); seq <= 200; seq++ {
		src.Seq = seq
		v := byte(seq)
		for i := range src.Traces[0].Codes8 {
			src.Traces[0].Codes8[i] = v
		}
		fo.publish(src)
	}
	close(done)
	wg.Wait()
}

// BenchmarkPublishToWake is the time from a source's publish to its parked
// waiter running with the frame copied, at a scope's frame rate, polled and
// notified.
// TRLC-LINKS: REQ-DSO-020
func BenchmarkPublishToWake(b *testing.B) {
	run := func(b *testing.B, src Source[sample.Frame], publish func()) {
		fo := NewFrames()
		stop := make(chan struct{})
		defer close(stop)
		go fo.Run(src, stop)
		type wake struct {
			seq uint64
			at  time.Time
		}
		woke := make(chan wake)
		go func() {
			for seq := uint64(0); ; {
				seq = fo.WaitNext(seq, time.Minute)
				select {
				case woke <- wake{seq, time.Now()}:
				case <-stop:
					return
				}
			}
		}()
		var sum, worst time.Duration
		lo := time.Hour
		for i := range b.N {
			time.Sleep(23*time.Millisecond + time.Duration(i*1700%10000)*time.Microsecond)
			at := time.Now()
			publish()
			d := (<-woke).at.Sub(at)
			sum, worst, lo = sum+d, max(worst, d), min(lo, d)
		}
		b.ReportMetric(float64(sum.Microseconds())/float64(b.N), "us-mean")
		b.ReportMetric(float64(worst.Microseconds()), "us-max")
		b.ReportMetric(float64(lo.Microseconds()), "us-min")
		b.ReportMetric(0, "ns/op")
	}
	b.Run("polled", func(b *testing.B) {
		src := &tickSource{}
		run(b, src, func() { src.fresh.Store(true) })
	})
	b.Run("notified", func(b *testing.B) {
		src := &notifySource{news: make(chan struct{}, 1)}
		run(b, src, src.publish)
	})
}
