// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT

package scopeweb_test

import "testing"

// TestGUIWalkBrowser drives what a walk through the page's controls found wrong
// (gui_walk_browser.mjs, a case for each) on the SDS1102CML+'s demo.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-204, REQ-DSO-301
func TestGUIWalkBrowser(t *testing.T) { demoDriver(t, "gui_walk_browser.mjs") }
