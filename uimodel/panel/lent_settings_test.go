// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The scope ending while AUTO or a search for a bus runs puts every setting back
// before the panel's end is reported, and until then the settings are not the
// user's own.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-137, REQ-DSO-223, REQ-DSO-293
func TestTheEndPutsTheSettingsBack(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name  string
		begin func(*testing.T, *Controller)
	}{
		{"AUTO's sweep", func(t *testing.T, c *Controller) { t.Helper(); pressAuto(t, c, false) }},
		{"AUTO's search for the bus", func(t *testing.T, c *Controller) { t.Helper(); pressAuto(t, c, true) }},
		{"Auto-detect", func(t *testing.T, c *Controller) {
			t.Helper()
			was := c.snap().st.TdivSet()
			c.autoDecodeBus()
			for end := time.Now().Add(time.Minute); c.snap().st.TdivSet() == was; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) || !c.searching() {
					t.Fatal("the search never stepped the time/div: it proves nothing")
				}
			}
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, _, before := searchBench(t, wsview.Bus, tone)
				if !b.c.SettingsOwn() {
					t.Fatal("the settings are not the user's before anything runs")
				}
				x.begin(t, b.c)
				if b.c.SettingsOwn() {
					t.Error("the search's settings pass for the user's")
				}
				at := time.Now()
				<-b.c.End()
				if took := time.Since(at); took > time.Second {
					t.Errorf("the end took %v", took)
				}
				if !b.c.SettingsOwn() {
					t.Error("the settings are not the user's again")
				}
				if d := settingsDiffer(before, allSettings(b.c)); len(d) > 0 {
					t.Errorf("not as before: %v", d)
				}
			})
		})
	}
}

// jobsOfTheUsersSettings are the functions that start a job on the settings as
// the user has them. One that steps a setting to put it back is no job but work,
// or takes lend: SettingsOwn then answers for it.
var jobsOfTheUsersSettings = []string{
	"boot.go func() { c.writeBoot(t) }", // writes the next boot's file
	"decode_auto.go autoDecode",         // which is work itself
	"jobs.go func() {",                  // work's own
	"jobs.go look",                      // looks at the locks a fault may have left held
	"mask.go func() { c.maskBuildRun(gen, n, tol[0], tol[1], ch, st.TrigPosFrac) }",
	"panel_dispatch.go func() { c.soundKept(stop) }",
	"save_recall.go func() {", // the screenshot
	"save_recall.go run",      // writes the setup taken before it began
	"serial_trigger.go c.syncSerialBus",
	"spi_timing.go c.syncSerialBus",
	"superres.go c.srSeeder",
	"superres.go func() { c.srLoop(stop, st, span, seedTdiv, lanes) }",
	"superres_fpga.go func() {",
	"ws_bus.go fn", // offPanel: a stream's start and stop
}

// Every job of the panel is one that is known to leave the user's settings
// alone: a new one is looked at here, and lends them if it does not.
// TRLC-LINKS: REQ-DSO-293
func TestEveryJobAnswersForTheSettings(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	job := regexp.MustCompile(`c\.job\((func\(\) \{ .* \}|func\(\) \{|[\w.]+)`)
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range job.FindAllStringSubmatch(string(src), -1) {
			name := f.Name() + " " + strings.Replace(m[1], "c.autoDecode", "autoDecode", 1)
			if !slices.Contains(jobsOfTheUsersSettings, name) {
				t.Errorf("a job not looked at: %q", name)
			}
		}
	}
}
