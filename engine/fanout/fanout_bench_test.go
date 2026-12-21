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
