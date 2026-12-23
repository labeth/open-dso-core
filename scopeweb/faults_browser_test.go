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

// TestFaultsBrowser holds the page to a scope and a network that misbehave
// (faults_browser.mjs): replies that never come, errors, late answers and a
// real board's status, on the SDS1102CML+'s demo. FAULTS_CASES names the cases to
// run (comma separated), all without it.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-301, REQ-DSO-302, REQ-DSO-303
func TestFaultsBrowser(t *testing.T) {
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
	if _, _, err := simdemo.Start(t.Context(), []byte(c.Profile), d, simdemo.Options{
		Logf: demotest.Logf(t), Version: "test", Serve: func(h http.Handler) { web = h },
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(web)
	defer srv.Close()

	cmd := exec.CommandContext(t.Context(), "node", "faults_browser.mjs", srv.URL, os.Getenv("FAULTS_CASES"))
	cmd.Dir = webclient.Dir()
	out, err := cmd.CombinedOutput()
	t.Logf("faults_browser.mjs:\n%s", out)
	if strings.HasPrefix(strings.TrimSpace(string(out)), "SKIP") {
		testenv.SkipBrowser(t, "browser unavailable")
	}
	if err != nil || !strings.Contains(string(out), "ALL PASS") {
		t.Fatalf("the page did not hold up: %v", err)
	}
}
