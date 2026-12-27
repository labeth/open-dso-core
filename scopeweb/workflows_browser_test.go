// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT

package scopeweb_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/simdemo"
	"github.com/labeth/open-dso-core/simdemo/demotest"
	"github.com/labeth/open-dso-core/testenv"
	"github.com/labeth/open-dso-core/webclient"
)

// TestWorkflowsBrowser drives the operator's workflows (workflows_browser.mjs)
// on the page of a whole simulated scope, the SDS1102CML+'s demo.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-204, REQ-DSO-227, REQ-DSO-301, REQ-DSO-307, REQ-DSO-312, REQ-DSO-314, REQ-DSO-315, REQ-DSO-316
func TestWorkflowsBrowser(t *testing.T) { demoDriver(t, "workflows_browser.mjs") }

// demoDriver runs a browser driver on the page of the SDS1102CML+'s demo.
// TRLC-LINKS: REQ-DSO-180
func demoDriver(t *testing.T, script string) {
	t.Helper()
	testenv.NeedNode(t)
	raw, err := os.ReadFile(filepath.Join(simdemo.CompositionsDir(), "open-sds1000cml.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Profile string `json:"profile"`
		Demo    string `json:"demo"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	d, err := simdemo.ParseDemo([]byte(c.Demo))
	if err != nil {
		t.Fatal(err)
	}
	var web http.Handler
	demotest.Start(t, []byte(c.Profile), d, simdemo.Options{
		Logf: t.Logf, Version: "test", Serve: func(h http.Handler) { web = h },
	})
	srv := httptest.NewServer(web)
	defer srv.Close()

	cmd := exec.CommandContext(t.Context(), "node", script, srv.URL)
	cmd.Dir = webclient.Dir()
	out, err := cmd.CombinedOutput()
	t.Logf("%s:\n%s", script, out)
	if strings.HasPrefix(strings.TrimSpace(string(out)), "SKIP") {
		testenv.SkipBrowser(t, "browser unavailable")
	}
	if err != nil || !strings.Contains(string(out), "ALL PASS") {
		t.Fatalf("%s did not pass: %v", script, err)
	}
}
