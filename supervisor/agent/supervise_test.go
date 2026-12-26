// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/supervisor/slots"
)

// writeSlotBinary drops a runnable /bin/sh script into a slot so the real
// launch path (exec + process group + health watcher) can run against it.
// TRLC-LINKS: REQ-DSO-028
func writeSlotBinary(t *testing.T, a *Agent, slot, script string) {
	t.Helper()
	if err := os.MkdirAll(a.store.SlotDir(slot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.store.BinPath(slot), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TRLC-LINKS: REQ-DSO-028, REQ-DSO-117
func appOf(a *Agent) appState {
	a.appMu.Lock()
	defer a.appMu.Unlock()
	return a.app
}

// TRLC-LINKS: REQ-DSO-117
func pausedOf(a *Agent) bool {
	a.appMu.Lock()
	defer a.appMu.Unlock()
	return a.paused
}

// ---- pickSlot ladder --------------------------------------------------------

// TRLC-LINKS: REQ-DSO-028
func TestPickSlotNothingInstalled(t *testing.T) {
	a := testAgent(t)
	if err := a.store.Init(); err != nil {
		t.Fatal(err)
	}
	if slot := a.pickSlot(); slot != "" {
		t.Errorf("pickSlot = %q, want empty", slot)
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestPickSlotActive(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	if slot := a.pickSlot(); slot != slots.SlotA {
		t.Errorf("pickSlot = %q, want A", slot)
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestPickSlotFallsBackToConfirmed(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	if err := a.store.SetActive(slots.SlotB); err != nil { // B has no binary
		t.Fatal(err)
	}
	if err := a.store.SetConfirmed(slots.SlotA); err != nil {
		t.Fatal(err)
	}
	if slot := a.pickSlot(); slot != slots.SlotA {
		t.Errorf("pickSlot = %q, want the confirmed fallback A", slot)
	}
}

// ---- crash-loop counting -> rollback ladder ---------------------------------

// TRLC-LINKS: REQ-DSO-028
func TestRollbackBelowThresholdDoesNothing(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	writeSlotBinary(t, a, slots.SlotB, "exit 0")
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)

	for range a.cfg.MaxFails - 1 {
		a.bumpFail("crash")
	}
	a.rollbackIfNeeded(slots.SlotB)
	if got := a.store.Active(); got != slots.SlotB {
		t.Errorf("active flipped to %s below the fail threshold", got)
	}
	if f := appOf(a).Fails; f != a.cfg.MaxFails-1 {
		t.Errorf("Fails = %d, want %d (must carry across launches)", f, a.cfg.MaxFails-1)
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestRollbackToConfirmedAtThreshold(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	writeSlotBinary(t, a, slots.SlotB, "exit 0")
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)

	for range a.cfg.MaxFails {
		a.bumpFail("crash")
	}
	a.rollbackIfNeeded(slots.SlotB)
	if got := a.store.Active(); got != slots.SlotA {
		t.Errorf("active = %s, want rollback to confirmed A", got)
	}
	if f := appOf(a).Fails; f != 0 {
		t.Errorf("Fails = %d, want reset to 0 after rollback", f)
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestRollbackExhaustedKeepsRetrying(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0") // no other binary anywhere

	for range a.cfg.MaxFails {
		a.bumpFail("crash")
	}
	a.rollbackIfNeeded(slots.SlotA)
	a.appMu.Lock()
	fails := a.app.Fails
	a.appMu.Unlock()
	if fails != a.cfg.MaxFails {
		t.Errorf("Fails = %d, want %d (nothing to roll back to; count stands)", fails, a.cfg.MaxFails)
	}
	if got := a.store.Active(); got != slots.SlotA {
		t.Errorf("active = %s, want unchanged A", got)
	}
}

// A stick without a confirmed pointer (laid out by make dist, or the file
// damaged): the first app that runs well is confirmed all the same, and an
// update that fails after it goes back to it.
// TRLC-LINKS: REQ-DSO-028
func TestWithoutAConfirmedFileTheGoodAppIsConfirmed(t *testing.T) {
	for name, text := range map[string]string{"missing": "", "damaged": "\x00\x00"} {
		a := testAgent(t)
		_ = a.store.Init()
		writeSlotBinary(t, a, slots.SlotA, "exit 0 # good")
		writeSlotBinary(t, a, slots.SlotB, "exit 1 # the update")
		file := filepath.Join(a.store.Root(), "confirmed")
		if text != "" {
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		a.confirmIfStable(slots.SlotA, healthStatus{HealthyOnce: true}, time.Hour)
		if got := textOf(file); got != "A" {
			t.Errorf("%s: the file says %q after a stable run of A", name, got)
		}
		_ = a.store.SetActive(slots.SlotB)
		for range a.cfg.MaxFails {
			a.bumpFail("crash")
		}
		a.rollbackIfNeeded(slots.SlotB)
		if got := a.store.Active(); got != slots.SlotA {
			t.Errorf("%s: active %s after the update failed, want A", name, got)
		}
	}
}

// With nothing confirmed a failing app gives way to the other slot: it is not
// taken for the confirmed one because it is active.
// TRLC-LINKS: REQ-DSO-028
func TestWithNothingConfirmedAFailingAppGivesWay(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	writeSlotBinary(t, a, slots.SlotB, "exit 1")
	_ = a.store.SetActive(slots.SlotB)
	for range a.cfg.MaxFails {
		a.bumpFail("crash")
	}
	a.rollbackIfNeeded(slots.SlotB)
	if got, conf := a.store.Active(), a.store.Confirmed(); got != slots.SlotA || conf != "" {
		t.Errorf("active %s, confirmed %q", got, conf)
	}
}

// A rollback whose pointer did not reach the stick is not reported as done,
// and is tried again after the next failure.
// TRLC-LINKS: REQ-DSO-028
func TestARollbackThatWasNotStoredIsTriedAgain(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through a read-only directory")
	}
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	writeSlotBinary(t, a, slots.SlotB, "exit 1")
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)
	var events []string
	a.setEventFn(func(kind string, _ map[string]any) { events = append(events, kind) })
	for range a.cfg.MaxFails {
		a.bumpFail("crash")
	}
	if err := os.Chmod(a.store.Root(), 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(a.store.Root(), 0o755) }()
	a.rollbackIfNeeded(slots.SlotB)
	if slices.Contains(events, "app.rollback") || appOf(a).Fails != a.cfg.MaxFails {
		t.Errorf("events %v, %d failures", events, appOf(a).Fails)
	}
	if err := os.Chmod(a.store.Root(), 0o755); err != nil {
		t.Fatal(err)
	}
	a.bumpFail("crash")
	a.rollbackIfNeeded(slots.SlotB)
	if got := a.store.Active(); got != slots.SlotA || !slices.Contains(events, "app.rollback") {
		t.Errorf("active %s once the stick is writable, events %v", got, events)
	}
}

// An app that does not even start (a damaged file) gives way like one that
// crashes.
// TRLC-LINKS: REQ-DSO-028
func TestAnAppThatDoesNotStartIsRolledBack(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	a.cfg.MaxFails = 1
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	if err := os.WriteFile(a.store.BinPath(slots.SlotB), []byte("\x7fELF damaged"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)
	a.runAppOnce(slots.SlotB)
	if got := a.store.Active(); got != slots.SlotA {
		t.Errorf("active %s, want A", got)
	}
}

// ---- orphan adoption --------------------------------------------------------

// TRLC-LINKS: REQ-DSO-028
func TestOrphanAppPid(t *testing.T) {
	a := testAgent(t)
	pidFile := a.pidPath(appPidFile)

	if pid := a.orphanAppPid(); pid != -1 {
		t.Errorf("no pid file: got %d, want -1", pid)
	}
	if err := os.WriteFile(pidFile, []byte("zork\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pid := a.orphanAppPid(); pid != -1 {
		t.Errorf("garbage pid file: got %d, want -1", pid)
	}
	if err := os.WriteFile(pidFile, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pid := a.orphanAppPid(); pid != -1 {
		t.Errorf("pid 1 must never be adopted: got %d", pid)
	}
	if err := os.WriteFile(pidFile, []byte("999999999\n"), 0o644); err != nil { // beyond pid_max, never alive
		t.Fatal(err)
	}
	if pid := a.orphanAppPid(); pid != -1 {
		t.Errorf("dead pid: got %d, want -1", pid)
	}
	if err := os.WriteFile(pidFile, []byte("  "+strconv.Itoa(os.Getpid())+" \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pid := a.orphanAppPid(); pid != os.Getpid() {
		t.Errorf("live pid: got %d, want %d", pid, os.Getpid())
	}
}

// TRLC-LINKS: REQ-DSO-028, REQ-DSO-117
func TestSuperviseAdoptedTornDownByControl(t *testing.T) {
	a := testAgent(t)
	// A live process standing in for an app left by a previous agent
	// generation. Reap it promptly so /proc/<pid> disappears on SIGTERM.
	cmd := exec.CommandContext(t.Context(), "sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	pid := cmd.Process.Pid
	// Seed a health token so the adopted app polls healthy and only the
	// control request can end the loop.
	if err := os.WriteFile(a.cfg.HealthPath(), []byte("adopted-ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.pidPath(appPidFile), []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() { a.superviseAdopted(pid); close(done) }()

	if err := a.ctlRequest("stop", 5*time.Second); err != nil {
		t.Fatalf("ctl stop on adopted app: %v", err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("superviseAdopted did not return after ctl stop")
	}
	if !pausedOf(a) {
		t.Error("stop must pause the supervisor")
	}
	if _, err := os.Stat(a.pidPath(appPidFile)); !os.IsNotExist(err) {
		t.Error("pid file must be removed on teardown")
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestSuperviseAdoptedKillsWhenNoHealthEverArrives(t *testing.T) {
	a := testAgent(t)
	cmd := exec.CommandContext(t.Context(), "sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	pid := cmd.Process.Pid
	// No health token: superviseAdopted backdates started by an hour, so the
	// grace deadline has long passed and the first verdict kills it.
	done := make(chan struct{})
	go func() { a.superviseAdopted(pid); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("unhealthy adopted app was not torn down")
	}
	st := appOf(a)
	if st.Fails != 1 {
		t.Errorf("Fails = %d, want 1", st.Fails)
	}
	if !strings.HasPrefix(st.LastExit, "adopted:") {
		t.Errorf("LastExit = %q, want an adopted: reason", st.LastExit)
	}
}

// ---- control plumbing -------------------------------------------------------

// TRLC-LINKS: REQ-DSO-117
func TestIdleWaitServicesControlOps(t *testing.T) {
	a := testAgent(t)

	go a.idleWait(5 * time.Second)
	if err := a.ctlRequest("stop", 2*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !pausedOf(a) {
		t.Error("stop must set paused")
	}

	go a.idleWait(5 * time.Second)
	if err := a.ctlRequest("start", 2*time.Second); err != nil {
		t.Fatalf("start: %v", err)
	}
	if pausedOf(a) {
		t.Error("start must clear paused")
	}

	go a.idleWait(5 * time.Second)
	if err := a.ctlRequest("restart", 2*time.Second); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if pausedOf(a) {
		t.Error("restart must clear paused")
	}

	go a.idleWait(5 * time.Second)
	if err := a.ctlRequest("frobnicate", 2*time.Second); err == nil ||
		!strings.Contains(err.Error(), "unknown op") {
		t.Errorf("unknown op error = %v", err)
	}
}

// TRLC-LINKS: REQ-DSO-117
func TestCtlRequestTimesOutWithoutSupervisor(t *testing.T) {
	a := testAgent(t)
	start := time.Now()
	err := a.ctlRequest("stop", 200*time.Millisecond)
	if err == nil {
		t.Fatal("ctlRequest with no supervisor must time out")
	}
	if !strings.Contains(err.Error(), "supervisor") {
		t.Errorf("err = %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("timeout took far longer than requested")
	}
}

// ---- runAppOnce outcome classification (real exec of throwaway scripts) -----

// TRLC-LINKS: REQ-DSO-028
func TestRunAppOnceStableRunConfirmsSlot(t *testing.T) {
	t.Setenv("OTA_STABLE", "0.3")
	t.Setenv("OTA_APP_GRACE", "10")
	t.Setenv("OTA_HEALTH_TIMEOUT", "10")
	a := testAgent(t)
	_ = a.store.Init()
	// App proves liveness by rewriting the token, runs past STABLE, exits 0.
	writeSlotBinary(t, a, slots.SlotB,
		`i=0
while [ $i -lt 8 ]; do
  echo tick$i > "$OTA_HEALTH_PATH"
  i=$((i+1))
  sleep 0.1
done`)
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA) // so the confirm transition is observable

	a.runAppOnce(slots.SlotB)

	if got := a.store.Confirmed(); got != slots.SlotB {
		t.Errorf("confirmed = %s, want B after a stable healthy run", got)
	}
	st := appOf(a)
	if st.Fails != 0 {
		t.Errorf("Fails = %d, want 0", st.Fails)
	}
	if st.LastExit != "exited" {
		t.Errorf("LastExit = %q, want exited", st.LastExit)
	}
}

// An app runs until an operator restart (the next update); it must be confirmed
// while it runs, or that update overwrites the confirmed slot and a crash-looping
// update cannot roll back to the previous version.
// TRLC-LINKS: REQ-DSO-028
func TestRunAppOnceConfirmsSlotWhileRunning(t *testing.T) {
	t.Setenv("OTA_STABLE", "0.3")
	t.Setenv("OTA_APP_GRACE", "10")
	t.Setenv("OTA_HEALTH_TIMEOUT", "10")
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotB,
		`while true; do
  date +%s%N > "$OTA_HEALTH_PATH"
  sleep 0.1
done`)
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)

	done := make(chan struct{})
	go func() { a.runAppOnce(slots.SlotB); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for a.store.Confirmed() != slots.SlotB && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	got := a.store.Confirmed()
	if err := a.ctlRequest("restart", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	<-done
	if got != slots.SlotB {
		t.Errorf("confirmed = %s while B ran healthy past STABLE, want B", got)
	}
	// The operator restart is not a failure and keeps the confirmation.
	if c := a.store.Confirmed(); c != slots.SlotB {
		t.Errorf("confirmed after restart = %s, want B", c)
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestRunAppOnceCrashCountsAsFailure(t *testing.T) {
	t.Setenv("OTA_APP_GRACE", "10")
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 3")

	a.runAppOnce(slots.SlotA)

	st := appOf(a)
	if st.Fails != 1 {
		t.Errorf("Fails = %d, want 1", st.Fails)
	}
	if !strings.Contains(st.LastExit, "exit status 3") {
		t.Errorf("LastExit = %q, want it to carry the exit status", st.LastExit)
	}
	if got := a.store.Confirmed(); got != "" {
		t.Errorf("confirmed = %s — a crash must not confirm anything", got)
	}
}

// TRLC-LINKS: REQ-DSO-028
func TestRunAppOnceStaleHealthGetsTerminated(t *testing.T) {
	t.Setenv("OTA_APP_GRACE", "10")
	t.Setenv("OTA_HEALTH_TIMEOUT", "0.3")
	t.Setenv("OTA_STABLE", "30")
	a := testAgent(t)
	_ = a.store.Init()
	// One health report, then silence: the watcher must declare it stale and
	// the supervisor must SIGTERM the process group.
	writeSlotBinary(t, a, slots.SlotA,
		`echo alive > "$OTA_HEALTH_PATH"
sleep 30`)

	start := time.Now()
	a.runAppOnce(slots.SlotA)
	if time.Since(start) > 15*time.Second {
		t.Error("stale app was not terminated promptly")
	}
	st := appOf(a)
	if st.Fails != 1 {
		t.Errorf("Fails = %d, want 1", st.Fails)
	}
	if !strings.Contains(st.LastExit, "health token stale") {
		t.Errorf("LastExit = %q, want the staleness reason", st.LastExit)
	}
}

// An app that hangs before its stable time is up is not confirmed, and counts
// as failed: neither the time until the hang is found nor the seconds it takes
// to end a program that ignores the signal make its run a stable one.
// TRLC-LINKS: REQ-DSO-028, REQ-DSO-105
func TestAHangBeforeTheStableTimeIsNotConfirmed(t *testing.T) {
	const hangs = `trap "" TERM
for i in 1 2 3 4 5 6 7 8; do echo $i > "$OTA_HEALTH_PATH"; sleep 0.1; done
while :; do sleep 1; done`
	for _, c := range []struct {
		name    string
		timeout time.Duration
	}{
		{"found before the stable time", 600 * time.Millisecond},
		{"found after it", 2500 * time.Millisecond},
	} {
		a := testAgent(t)
		_ = a.store.Init()
		a.cfg.AppGrace, a.cfg.HealthTimeout, a.cfg.Stable = 10*time.Second, c.timeout, 2*time.Second
		writeSlotBinary(t, a, slots.SlotB, hangs)
		_ = a.store.SetActive(slots.SlotB)
		_ = a.store.SetConfirmed(slots.SlotA)
		a.runAppOnce(slots.SlotB)
		if got, app := a.store.Confirmed(), appOf(a); got != slots.SlotA || app.Fails != 1 {
			t.Errorf("%s: confirmed %s, %d failures (%s)", c.name, got, app.Fails, app.LastExit)
		}
	}
}

// TestConfirmRetriesAfterAFailedWrite: a confirm write that fails (the stick
// flipped read-only) is not taken as done: the confirmed pointer stays where
// it was, and the next tick once the stick takes writes again confirms.
// TRLC-LINKS: REQ-DSO-028
func TestConfirmRetriesAfterAFailedWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through a read-only directory")
	}
	a := testAgent(t)
	if err := a.store.Init(); err != nil {
		t.Fatal(err)
	}
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)
	root := filepath.Dir(a.store.SlotDir(slots.SlotA))
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(root, 0o755) }()
	hs := healthStatus{HealthyOnce: true}
	a.confirmIfStable(slots.SlotB, hs, time.Hour)
	if got := a.store.Confirmed(); got != slots.SlotA || a.confirmedRun == slots.SlotB {
		t.Fatalf("a failed write taken as done: confirmed %s, run %q", got, a.confirmedRun)
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	a.confirmIfStable(slots.SlotB, hs, time.Hour)
	if got := a.store.Confirmed(); got != slots.SlotB || a.confirmedRun != slots.SlotB {
		t.Fatalf("not confirmed once writable: confirmed %s, run %q", got, a.confirmedRun)
	}
}

// An app adopted before it was confirmed is confirmed after its stable time
// under the new agent: the next update must not take its slot for the spare
// one. The slot is the one its process runs from.
// TRLC-LINKS: REQ-DSO-028
func TestAnAdoptedAppIsConfirmed(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	a.cfg.Stable, a.cfg.HealthTimeout = 1200*time.Millisecond, time.Minute
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := slots.CopyExecutable(self, a.store.BinPath(slots.SlotB)); err != nil {
		t.Fatal(err)
	}
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	_ = a.store.SetConfirmed(slots.SlotA)
	_ = a.store.SetActive(slots.SlotB)
	cmd := exec.CommandContext(t.Context(), a.store.BinPath(slots.SlotB), "-test.run=^TestStayHelper$")
	cmd.Env = append(os.Environ(), "STAY_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	if err := os.WriteFile(a.cfg.HealthPath(), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	reports := time.NewTicker(100 * time.Millisecond)
	defer reports.Stop()
	go func() { // the app's health reports
		for n := range reports.C {
			_ = os.WriteFile(a.cfg.HealthPath(), []byte(n.String()), 0o644)
		}
	}()
	done := make(chan struct{})
	go func() { a.superviseAdopted(cmd.Process.Pid); close(done) }()
	time.Sleep(700 * time.Millisecond)
	if got := a.store.Confirmed(); got != slots.SlotA {
		t.Errorf("confirmed %s before the stable time", got)
	}
	for end := time.Now().Add(5 * time.Second); a.store.Confirmed() != slots.SlotB && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	if got, app := a.store.Confirmed(), appOf(a); got != slots.SlotB || app.Slot != slots.SlotB || !app.Adopted {
		t.Errorf("confirmed %s, app %+v", got, app)
	}
	if err := a.ctlRequest(opStop, 5*time.Second); err != nil {
		t.Error(err)
	}
	<-done
}

// TestStayHelper is the app TestAnAdoptedAppIsConfirmed adopts; run directly
// it does nothing.
// TRLC-LINKS: REQ-DSO-028
func TestStayHelper(t *testing.T) {
	if os.Getenv("STAY_HELPER") != "1" {
		t.Skip("helper process only")
	}
	time.Sleep(20 * time.Second)
}

// A rollback does not undo an update that runs at the same time, or one that
// ended just before it.
// TRLC-LINKS: REQ-DSO-028
func TestARollbackLeavesAnUpdateAlone(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0")
	writeSlotBinary(t, a, slots.SlotB, "exit 1")
	_ = a.store.SetConfirmed(slots.SlotA)
	_ = a.store.SetActive(slots.SlotB)
	for range a.cfg.MaxFails {
		a.bumpFail("crash")
	}
	a.updMu.Lock()
	a.rollbackIfNeeded(slots.SlotB)
	a.updMu.Unlock()
	if got := a.store.Active(); got != slots.SlotB {
		t.Errorf("active %s during an update", got)
	}
	// A failed; B was made active since
	_ = a.store.SetConfirmed(slots.SlotB)
	_ = a.store.SetActive(slots.SlotB)
	var events []string
	a.setEventFn(func(kind string, _ map[string]any) { events = append(events, kind) })
	a.rollbackIfNeeded(slots.SlotA)
	if len(events) != 0 || a.store.Active() != slots.SlotB {
		t.Errorf("events %v, active %s after the choice of B", events, a.store.Active())
	}
	a.rollbackIfNeeded(slots.SlotB)
	if len(events) == 0 {
		t.Error("the lock is not given back")
	}
}

// An adopted app is ended with the programs it started.
// TRLC-LINKS: REQ-DSO-028
func TestAnAdoptedAppEndsWithItsChildren(t *testing.T) {
	a := testAgent(t)
	pidFile := filepath.Join(t.TempDir(), "child")
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `sleep 60 & echo $! > "$1.tmp"; mv "$1.tmp" "$1"; wait`, "sh", pidFile)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	child := 0
	for end := time.Now().Add(5 * time.Second); child == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		child, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if child == 0 {
		t.Fatal("no child")
	}
	a.killPid(cmd.Process.Pid)
	if a.board.Alive(cmd.Process.Pid) {
		t.Error("the app runs on")
	}
	for end := time.Now().Add(2 * time.Second); a.board.Alive(child); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			_ = syscall.Kill(child, syscall.SIGKILL)
			t.Fatal("its child runs on")
		}
	}
}

// Stop may be asked for by a signal and an update at once.
// TRLC-LINKS: REQ-DSO-108
func TestStopIsSafeToAskForTwice(t *testing.T) {
	for range 200 {
		a := testAgent(t)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 8 {
			wg.Go(func() { <-start; a.Stop() })
		}
		close(start)
		wg.Wait()
	}
}
