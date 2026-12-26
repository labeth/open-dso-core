// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
)

// Every field a setup of release 1.5.1 holds (core cd8f7530, settings.go), by
// its place in the file, is in one of the three tables below.

// keptFrom151 are the fields that mean now what they meant there.
var keptFrom151 = []string{
	"acq.avg_count",
	"acq.mem_depth",
	"acq.mode",
	"acq.precision_rate_hz",
	"acq.roll_stream",
	"bode.dut",
	"bode.ref",
	"bode.set",
	"ch[].bwl",
	"ch[].coupling",
	"ch[].offset_set",
	"ch[].offset_v",
	"ch[].probe",
	"ch[].vdiv_v",
	"ch_more[].bwl",
	"ch_more[].coupling",
	"ch_more[].offset_set",
	"ch_more[].offset_v",
	"ch_more[].probe",
	"ch_more[].vdiv_v",
	"decode.baud",
	"decode.cha",
	"decode.chb",
	"decode.cpha",
	"decode.cpol",
	"decode.delay_auto",
	"decode.delay_ns",
	"decode.fine",
	"decode.format",
	"decode.frame_bits",
	"decode.layer",
	"decode.layer_addr",
	"decode.layer_dir",
	"decode.lsb",
	"decode.parity",
	"decode.proto",
	"decode.stream_trig",
	"decode.stream_value",
	"display.cur_at",
	"display.cur_mode",
	"display.cur_sel",
	"display.cur_t[]",
	"display.cur_v[]",
	"display.cur_v_ch",
	"display.hidden[]",
	"display.hidden_more[]",
	"display.invert[]",
	"display.invert_more[]",
	"display.math_ch[]",
	"display.math_mode",
	"display.persist",
	"display.set",
	"display.show_meas",
	"display.xy_ch[]",
	"display.zoom",
	"display.zoom_off",
	"screen.off_min",
	"screen.saver_min",
	"screen.set",
	"serial.addr",
	"serial.armed",
	"serial.match",
	"serial.rw",
	"serial.set",
	"sound.a4",
	"sound.ab_in",
	"sound.ch",
	"sound.cycles",
	"sound.drift",
	"sound.env_cv",
	"sound.gate",
	"sound.gate_v",
	"sound.page",
	"sound.post_s",
	"sound.pre_s",
	"sound.range",
	"sound.ref",
	"sound.set",
	"sound.slow",
	"sound.trig_gate",
	"sound.voct_auto",
	"tdiv_s",
	"trigger.holdoff_s",
	"trigger.level_code",
	"trigger.level_set",
	"trigger.norm",
	"trigger.qualifiers.pulse_cond",
	"trigger.qualifiers.pulse_max_ns",
	"trigger.qualifiers.pulse_min_ns",
	"trigger.qualifiers.slope_cond",
	"trigger.qualifiers.slope_max_ns",
	"trigger.qualifiers.slope_min_ns",
	"trigger.qualifiers.video_line",
	"trigger.qualifiers.video_std",
	"trigger.source",
	"trigger.type",
	"ui.bus_eye",
	"ui.bus_stream",
	"ui.bus_visual",
	"ui.fft_source",
	"ui.mask_frames",
	"ui.mask_tol",
	"ui.master_depth",
	"ui.meas[]",
	"ui.meas_all",
	"ui.peaks",
	"ui.remote_notices",
	"ui.set",
	"ui.sr_ch",
	"ui.sr_grid",
	"ui.sr_stop",
	"ui.sr_target",
	"ui.views[]",
	"ui.workspace",
	"version",
	"vert_set",
	"view_mode",
}

// convertedFrom151 are those that mean something else now, with what they are
// loaded as from testdata/v1.5.1-every-field.json: its trigger is on C2, which
// is drawn upside down.
var convertedFrom151 = map[string]any{
	"trigger.pos_frac":             0.1,   // with pos_set, without which it is not taken
	"trigger.rising":               false, // was the signal's edge, is the one the screen shows
	"trigger.level_v":              -0.25, // likewise, in volts (level_code is the comparator's own word, and stays)
	"trigger.qualifiers.pulse_lvl": 0.75,  // shares of the swing, from its other end
	"trigger.qualifiers.slope_lo":  0.25,
	"trigger.qualifiers.slope_hi":  0.875,
	"trigger.qualifiers.video_neg": false,
	"decode.inverted":              nil,                                // not read for CAN and FlexRay there, whose line it turns now
	"acq.eres_len":                 float64(instrument.DefaultEresLen), // a length of 1 filtered nothing
}

// droppedFrom151 are those not taken, on purpose. A decode.proto of 1 (Auto) is
// a value that is not: it loads as decode off, as Auto is a search now and no
// decoder; 1.5.1 itself never saved it.
var droppedFrom151 = map[string]string{
	"display.cur_x[]": "the cursors' places on the screen: cur_t has them as times, which 1.5.1 loaded too",
	"display.cur_y[]": "the cursors' places on the screen: cur_v has them as volts, which 1.5.1 loaded too",
}

// leaves are the values of a JSON document by their places, a list's all under
// one name.
// TRLC-LINKS: REQ-DSO-089
func leaves(t *testing.T, raw []byte) map[string][]any {
	t.Helper()
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string][]any{}
	var walk func(x any, at string)
	walk = func(x any, at string) {
		switch v := x.(type) {
		case map[string]any:
			for k, y := range v {
				walk(y, strings.TrimPrefix(at+"."+k, "."))
			}
		case []any:
			for _, y := range v {
				walk(y, at+"[]")
			}
		default:
			out[at] = append(out[at], x)
		}
	}
	walk(doc, "")
	return out
}

// loaded151 is release 1.5.1's file name, and the file it is saved as after it
// has been read.
// TRLC-LINKS: REQ-DSO-089
func loaded151(t *testing.T, name string) (raw, now []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if now, err = Encode(s); err != nil {
		t.Fatal(err)
	}
	return raw, now
}

// zero reports values the file may leave out.
// TRLC-LINKS: REQ-DSO-089
func zero(vs []any) bool {
	return !slices.ContainsFunc(vs, func(v any) bool { return v != nil && !reflect.ValueOf(v).IsZero() })
}

// Each field of a setup saved by release 1.5.1 is loaded with the meaning it
// had there, or is dropped for a reason that is written down; none is forgotten.
// TRLC-LINKS: REQ-DSO-089
func TestEveryFieldOfRelease151(t *testing.T) {
	raw, now := loaded151(t, "v1.5.1-every-field.json")
	was, is := leaves(t, raw), leaves(t, now)
	known := map[string]int{}
	for _, name := range keptFrom151 {
		known[name]++
		if zero(was[name]) {
			t.Errorf("%s: the sample has no value to lose: it proves nothing", name)
		}
		if !reflect.DeepEqual(was[name], is[name]) {
			t.Errorf("%s was %v, is %v", name, was[name], is[name])
		}
	}
	for name, want := range convertedFrom151 {
		known[name]++
		if want == nil {
			if !zero(is[name]) {
				t.Errorf("%s is %v, want it left out", name, is[name])
			}
			continue
		}
		if !reflect.DeepEqual(is[name], []any{want}) {
			t.Errorf("%s was %v, is %v, want %v", name, was[name], is[name], want)
		}
	}
	for name, why := range droppedFrom151 {
		known[name]++
		if why == "" || is[name] != nil {
			t.Errorf("%s: dropped as %q, is %v", name, why, is[name])
		}
	}
	for name := range was {
		if known[name] != 1 {
			t.Errorf("%s is in %d of the tables", name, known[name])
		}
	}
	for name := range known {
		if was[name] == nil {
			t.Errorf("%s is no field of 1.5.1's", name)
		}
	}
	if !reflect.DeepEqual(is["trigger.pos_set"], []any{true}) || !reflect.DeepEqual(is["format"], []any{float64(Format)}) {
		t.Errorf("pos_set %v, format %v", is["trigger.pos_set"], is["format"])
	}
}

// The file release 1.5.1's own test kept (its settingstest golden, untouched)
// loses only what is dropped on purpose, and is converted once: saved again it
// is read as it is.
// TRLC-LINKS: REQ-DSO-089
func TestRelease151sOwnFile(t *testing.T) {
	raw, now := loaded151(t, "v1.5.1-scope-settings.json")
	was, is := leaves(t, raw), leaves(t, now)
	for name, v := range was {
		if _, dropped := droppedFrom151[name]; dropped || name == "acq.eres_len" || reflect.DeepEqual(v, is[name]) {
			continue
		}
		t.Errorf("%s was %v, is %v", name, v, is[name])
	}
	s, err := Parse(now)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Encode(s); err != nil || string(again) != string(now) {
		t.Errorf("read and saved once more it is another file (%v):\n%s\n%s", err, now, again)
	}
}

// The trigger is turned once, for the trigger's own channel drawn upside down,
// and only in a file of 1.x.
// TRLC-LINKS: REQ-DSO-089
func TestOnlyAnUpsideDownTriggerIsTurned(t *testing.T) {
	const old = `{"version":1%s,"trigger":{"rising":true,"source":%d,"type":%d,"pos_frac":%g%s},"display":{%s"invert":[true,false]}}`
	for _, x := range []struct {
		name         string
		format       string
		source, typ  int
		pos          float64
		more, set    string
		rising, kept bool
	}{
		{"C1, which is", "", 0, 0, 0.1, "", `"set":true,`, false, true},
		{"C2, which is not", "", 1, 0, 0.1, "", `"set":true,`, true, true},
		{"a pattern has no channel's slope", "", 0, int(instrument.TrigPattern), 0.1, "", `"set":true,`, true, true},
		{"a file without the invert block", "", 0, 0, 0.1, "", "", true, true},
		{"no place saved", "", 1, 0, 0, "", `"set":true,`, true, false},
		{"a place off the screen", "", 1, 0, 1.5, "", `"set":true,`, true, false},
		{"a build after 1.5.1 without the format", "", 0, 0, 0.1, `,"pos_set":true`, `"set":true,`, true, true},
		{"a file of now", `,"format":2`, 0, 0, 0.1, `,"pos_set":true`, `"set":true,`, true, true},
	} {
		s, err := Parse(fmt.Appendf(nil, old, x.format, x.source, x.typ, x.pos, x.more, x.set))
		if err != nil {
			t.Fatalf("%s: %v", x.name, err)
		}
		if s.Trigger.Rising != x.rising || s.Trigger.PosSet != x.kept {
			t.Errorf("%s: rising %v, position kept %v", x.name, s.Trigger.Rising, s.Trigger.PosSet)
		}
	}
}

// The setup memories go through the same conversion as the settings file.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func TestASlotOfRelease151(t *testing.T) {
	raw, _ := loaded151(t, "v1.5.1-every-field.json")
	kv := FileKV{Dir: t.TempDir()}
	for _, name := range []string{SlotFile(3), "bench.json"} {
		if err := kv.Put(name, raw); err != nil {
			t.Fatal(err)
		}
	}
	var got []Settings
	s := Slots{KV: kv, Key: SlotFile, Apply: func(x Settings) { got = append(got, x) }}
	if err := s.RecallSetup(3); err != nil {
		t.Fatal(err)
	}
	if err := s.RecallSetupFile("bench.json"); err != nil {
		t.Fatal(err)
	}
	peek, ok := s.PeekSetup(3)
	for _, x := range append(got, peek) {
		if !ok || x.Trigger.Rising || !x.Trigger.PosSet || x.Trigger.PosFrac != 0.1 {
			t.Errorf("trigger %+v", x.Trigger)
		}
	}
}

// The file's numbers of the two decoders are the decoders'.
// TRLC-LINKS: REQ-DSO-089
func TestTheOldDecodersNumbers(t *testing.T) {
	if oldProtoCAN != framecalc.ProtoCAN || oldProtoFlexRay != framecalc.ProtoFlexRay {
		t.Errorf("CAN %d and FlexRay %d", framecalc.ProtoCAN, framecalc.ProtoFlexRay)
	}
}
