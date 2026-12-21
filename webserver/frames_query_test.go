// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// checkQuery compares parseFrameParams with net/url's reading of the query.
// TRLC-LINKS: REQ-DSO-163
func checkQuery(t *testing.T, raw string) {
	t.Helper()
	q, err := url.ParseQuery(raw)
	if err != nil && strings.Contains(err.Error(), "exceeded") {
		return // net/url's limit on the number of parameters
	}
	want := frameParams{
		epoch: q.Get("epoch"), lease: q.Get("lease"), view: q.Get("view"), cols: screenCols,
		end: q.Get("end") == "1", full: q.Get("full") == "1", raw: q.Get("raw") == "1", v2: q.Get("v") == "2",
	}
	if n, err := strconv.ParseUint(q.Get("since"), 10, 64); err == nil {
		want.since = n
	}
	if n, err := strconv.Atoi(q.Get("cols")); err == nil {
		want.cols = n
	}
	want.cols = min(max(want.cols, 64), 4096)
	if n, err := strconv.Atoi(q.Get("waitms")); err == nil {
		want.waitms = min(max(n, 0), 2000)
	}
	if got := parseFrameParams(raw); got != want {
		t.Fatalf("%q:\n got %+v\nwant %+v", raw, got, want)
	}
}

// queries hold what net/url treats specially: repeated keys, empty and
// missing values, escapes good and bad, '+', ';', numbers out of range.
var queries = []string{
	"", "&", "&&since=1&&", "=", "=5&since=4", "since", "since=", "since=&since=7", "since=5&since=7",
	"since=42&cols=2048&full=1&waitms=1000&epoch=17&view=-0.5,0.5,1024&v=2", "raw=1&lease=spectrum&waitms=300&v=2",
	"since=%34%32", "%73ince=42", "since=4%zz&since=8", "%zz=1&since=8", "since=+4", "lease=a+b", "cols=1;since=3&since=9",
	"since=1&full=1;", "since=99999999999999999999&waitms=99999999999999999999&cols=-99999999999999999999",
	"since=-1&waitms=-5&raw=2", "since=NaN&waitms=1e3&cols=812.5", "cols=0x40", "view=a=b=c", "since=1=2", "Since=3", "v=2&v=1", "epoch=\xff&lease=\x00",
	"since=1&" + "x=" + strings.Repeat("y", 1<<16) + "&full=1",
}

// TRLC-LINKS: REQ-DSO-163
func TestFrameParamsAsNetURL(t *testing.T) {
	for _, raw := range queries {
		checkQuery(t, raw)
	}
	if n := testing.AllocsPerRun(10, func() { parseFrameParams(queries[9]) }); n != 0 {
		t.Fatalf("the page's query allocates %v times", n)
	}
}

// TRLC-LINKS: REQ-DSO-163
func FuzzFrameParams(f *testing.F) {
	for _, raw := range queries {
		f.Add(raw)
	}
	f.Fuzz(checkQuery)
}

// A view that is no window (three finite numbers) ends the lease.
// TRLC-LINKS: REQ-DSO-163
func TestParseViewWindow(t *testing.T) {
	if vw, ok := parseViewWindow("-0.5,1e-3,1024"); !ok || vw != (ViewWindow{A: -0.5, B: 1e-3, Cols: 1024}) {
		t.Fatalf("%+v %v", vw, ok)
	}
	for _, v := range []string{"off", "1,2", "1,2,", "NaN,1,64", "1,Inf,64", "1,1e999,64", "1,2,3,4", ",,"} {
		if vw, ok := parseViewWindow(v); ok {
			t.Errorf("%q read as %+v", v, vw)
		}
	}
}
