//go:build linux && amd64 && !race

// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"encoding/binary"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/gesture"
)

// hdMost are the most million instructions a picture of a scene may take on a
// PC, a tenth over what it took when they were written. A picture that needs
// more on purpose raises its number here, and says why in the commit.
var hdMost = map[string]float64{
	"scope": 5.3, "bus": 3.9, "fft": 3.9, "fft_log": 3.95, "fft_focus": 2.85, "mask": 3.8, "mask_fail": 3.9, "measure": 5.85, "zoom": 5.8,
	"focus": 5.05, "maths": 4.2, "cursors": 5.3, "plane": 3.9, "plane_drawer": 4.2,
	"readings": 4.45, "types": 4.15, "keypad": 4.15,
	"bus_drawer": 3.85, "bus_errors": 3.85, "bus_none": 3.15, "bus_long": 6.15, "measure_add": 6.2,
}

// A picture takes no more instructions than its budget. Unlike its time their
// number is the same on a busy machine. It needs the processor's counter: where
// that is not to be had (most CI machines) nothing is tested, and the log says
// so; HD_COST=1 makes that a failure.
// TRLC-LINKS: REQ-DSO-416
func TestHDPictureCost(t *testing.T) {
	if testing.CoverMode() != "" {
		t.Skip("the counting of coverage is in it")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	count, stop, err := instructions()
	if err != nil {
		if os.Getenv("HD_COST") == "1" {
			t.Fatalf("no instruction counter: %v", err)
		}
		t.Skipf("NOT TESTED, no instruction counter: %v", err)
	}
	defer stop()
	scenes := hdSceneList(t)
	for _, w := range hdBenched {
		for i := range scenes {
			if scenes[i].name != w.scene {
				continue
			}
			f := *scenes[i].f
			sf, hd := render.NewImage32(&render.Metrics1024x600, w.format), &render.HD{}
			out := make([]gesture.Target, 0, render.HDTargets)
			picture := func() {
				f.Seq++
				hd.RenderHD(sf, &f, scenes[i].view, true)
				out = hd.TargetsHD(scenes[i].view, out[:0])
			}
			for range 5 {
				picture()
			}
			least := uint64(1 << 62)
			for range 20 {
				a := count()
				picture()
				least = min(least, count()-a)
			}
			got, most := float64(least)/1e6, hdMost[w.name]
			t.Logf("%-12s %.2f M instructions, of %.2f", w.name, got, most)
			if got > most {
				t.Errorf("%s: %.2f M instructions, its budget is %.2f", w.name, got, most)
			}
		}
	}
}

// instructions counts this thread's instructions outside the kernel.
// TRLC-LINKS: REQ-DSO-416
func instructions() (count func() uint64, stop func(), err error) {
	var attr [128]byte
	binary.LittleEndian.PutUint32(attr[4:], 128)        // size; type 0: hardware
	binary.LittleEndian.PutUint64(attr[8:], 1)          // PERF_COUNT_HW_INSTRUCTIONS
	binary.LittleEndian.PutUint64(attr[40:], 1<<5|1<<6) // exclude_kernel, exclude_hv
	fd, _, errno := syscall.Syscall6(syscall.SYS_PERF_EVENT_OPEN, uintptr(unsafe.Pointer(&attr[0])), 0, ^uintptr(0), ^uintptr(0), 0, 0)
	if errno != 0 {
		return nil, nil, errno
	}
	return func() uint64 {
		var b [8]byte
		_, _ = syscall.Read(int(fd), b[:])
		return binary.LittleEndian.Uint64(b[:])
	}, func() { _ = syscall.Close(int(fd)) }, nil
}
