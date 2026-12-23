// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/gesture"
)

// hdBenched are a picture of each workspace, the heaviest states, and those
// whose traces the hardware draws.
var hdBenched = []struct {
	name, scene string
	format      hal.PixelFormat
}{
	{"scope", "01_scope", hal.XRGB8888},
	{"bus", "17_bus", hal.XRGB8888},
	{"fft", "24_fft", hal.XRGB8888},
	{"measure", "23_measure", hal.XRGB8888},
	{"fft_log", "24_fft_log", hal.XRGB8888},
	{"fft_focus", "31_focus_fft", hal.XRGB8888},
	{"mask", "26_mask_run", hal.XRGB8888},
	{"mask_fail", "27_mask_fail", hal.XRGB8888},
	{"zoom", "28_zoom", hal.XRGB8888},
	{"focus", "31_focus", hal.XRGB8888},
	{"maths", "15_math", hal.XRGB8888},
	{"cursors", "30_cursors_closed", hal.XRGB8888},
	{"plane", "01_scope", hal.ARGB8888},
	{"plane_drawer", "03_channel", hal.ARGB8888},
	{"readings", "05_readings", hal.ARGB8888},
	{"types", "08_trigger_type", hal.ARGB8888},
	{"keypad", "04_keypad", hal.ARGB8888},
	{"bus_drawer", "19_bus_i2c", hal.XRGB8888},
	{"bus_errors", "41_errors_only", hal.XRGB8888},
	{"bus_none", "22_bus_none", hal.XRGB8888},
	{"bus_long", "bus_long", hal.XRGB8888},
	{"measure_add", "37_measure_add", hal.XRGB8888},
}

// BenchmarkHDPicture is a whole picture and its targets, of a new record each
// time. An A53 core is 10 to 15 times slower than a PC's (section 13 of the
// design); 25 pictures a second in half of one core is 20 ms a picture.
// TRLC-LINKS: REQ-DSO-416
func BenchmarkHDPicture(b *testing.B) {
	scenes := hdSceneList(b)
	for _, w := range hdBenched {
		for i := range scenes {
			if scenes[i].name != w.scene {
				continue
			}
			b.Run(w.name, func(b *testing.B) {
				f := *scenes[i].f
				sf, hd := render.NewImage32(&render.Metrics1024x600, w.format), &render.HD{}
				out := make([]gesture.Target, 0, render.HDTargets)
				b.ReportAllocs()
				for b.Loop() {
					f.Seq++
					hd.RenderHD(sf, &f, scenes[i].view, true)
					out = hd.TargetsHD(scenes[i].view, out[:0])
				}
			})
		}
	}
}
