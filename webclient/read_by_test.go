// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT

package webclient

import (
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// Every field of the instrument's state either is in the page's one list of what
// a reading depends on (READ_BY, app_core.js), or is said here not to change a
// reading: one added later fails this test until it is decided.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func TestEverySettingAReadingDependsOn(t *testing.T) {
	const no = "" // changes no reading of the record shown, or is no setting
	fields := map[string]string{
		"Channel.On": no, "Channel.Invert": "invert", "Channel.VoltsDiv": "vdiv", "Channel.OffsetV": "offset", "Channel.SkewS": "skew",
		"Channel.Coupling": "coupling", "Channel.BWLimit": "bwlimit", "Channel.Probe": "probe", "Channel.Impedance": "impedance",
		"State.Channels": no, // each field above
		"State.TimeDivS": "tdiv", "State.Mode": "acqmode", "State.EresLen": "eres", "State.Precision": "acqmode",
		"State.DelayS": no, "State.Depth": no, "State.Averages": no, "State.PrecisionRateHz": no, "State.Trigger": no, "State.LevelSet": no,
		"State.Qual": no, "State.Sweep": no, "State.Single": no, "State.Running": no, "State.SerialMode": no, "State.Serial": no,
		"State.ZoneMode": no, "State.Zones": no, "State.Mirrored": no, "State.CaptureGen": no, "State.ScaleGen": no,
	}
	src, err := FS.ReadFile("app_core.js")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?s)const READ_BY = \[.*?\n\];`).Find(src)
	var listed []string
	for _, m := range regexp.MustCompile(`set: "(\w+)"`).FindAllSubmatch(list, -1) {
		listed = append(listed, string(m[1]))
	}
	var used []string
	for _, ty := range []reflect.Type{reflect.TypeFor[hal.Channel](), reflect.TypeFor[instrument.State]()} {
		for f := range ty.Fields() {
			name := ty.Name() + "." + f.Name
			set, known := fields[name]
			if !known {
				t.Errorf("%s: does a reading depend on it? Then add it to READ_BY, and here", name)
			}
			if set != no {
				used = append(used, set)
			}
		}
	}
	slices.Sort(listed)
	slices.Sort(used)
	if used = slices.Compact(used); !slices.Equal(listed, used) {
		t.Errorf("READ_BY has %q, the state's settings are %q", listed, used)
	}
}
