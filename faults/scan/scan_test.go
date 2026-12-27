// ENGMODEL-OWNER-UNIT: FU-DSO-FAULTS

package scan

import (
	"os"
	"path/filepath"
	"testing"
)

// No goroutine of the core starts past package faults: a panic in it would end
// the scope's program. The programs of cmd, the session tools and the demos' tests run on
// a developer's computer; the supervisor is a program of its own.
// TRLC-LINKS: REQ-DSO-1101
func TestEveryGoroutineOfTheCoreIsKept(t *testing.T) {
	bare, err := Bare(filepath.Join("..", ".."), "cmd", "session", "supervisor", "faults", "simdemo/demotest")
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range bare {
		t.Errorf("%s: start it with a faults.Keeper", at)
	}
}

// The scan finds each way to start one, and not the Keeper's.
// TRLC-LINKS: REQ-DSO-1101
func TestBareFindsEachWay(t *testing.T) {
	dir := t.TempDir()
	src := `package x
func f() {
	go g()
	go func() {}()
	wg.Go(func() {})
	time.AfterFunc(d, g)
	k.Go("a", g)
	k.GoIn(&wg, "b", g)
	k.After(d, "c", g)
}`
	for name, body := range map[string]string{"x.go": src, "x_test.go": src, "skipped/y.go": src} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := Bare(dir, "skipped"); err != nil || len(got) != 4 {
		t.Errorf("%v, %v", got, err)
	}
}
