// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"debug/buildinfo"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/supervisor/slots"
)

// mustData re-marshals a handler's Data so tests can decode it into the shape
// the otactl side would see on the wire.
// TRLC-LINKS: REQ-DSO-029, REQ-DSO-106, REQ-DSO-113, REQ-DSO-114, REQ-DSO-115, REQ-DSO-116, REQ-DSO-117, REQ-DSO-118, REQ-DSO-119, REQ-DSO-120, REQ-DSO-121
func mustData[T any](t *testing.T, resp Response) T {
	t.Helper()
	b, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("marshal data: %v", err)
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode data %s: %v", b, err)
	}
	return v
}

// TRLC-LINKS: REQ-DSO-113
func TestHelpListsEveryRegisteredCommand(t *testing.T) {
	a := testAgent(t)
	resp := a.Dispatch([]byte(`{"cmd":"help"}`))
	if !resp.OK {
		t.Fatalf("help: %s", resp.Err)
	}
	got := mustData[struct {
		Commands []string `json:"commands"`
	}](t, resp)
	want := make([]string, 0, len(handlers))
	for k := range handlers {
		want = append(want, k)
	}
	sort.Strings(want)
	if len(got.Commands) != len(want) {
		t.Fatalf("help lists %d commands, registry has %d:\n got %v\nwant %v",
			len(got.Commands), len(want), got.Commands, want)
	}
	for i := range want {
		if got.Commands[i] != want[i] {
			t.Errorf("commands[%d] = %q, want %q", i, got.Commands[i], want[i])
		}
	}
}

// TRLC-LINKS: REQ-DSO-114
func TestStatusHandlerShape(t *testing.T) {
	a := testAgent(t)
	// Round-trip through DispatchJSON: the exact bytes otactl would parse.
	raw := a.DispatchJSON([]byte(`{"cmd":"status"}`))
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Device    string         `json:"device"`
			TakenOver bool           `json:"taken_over"`
			FDs       map[string]int `json:"inherited_fds"`
			App       struct {
				Running bool `json:"running"`
			} `json:"app"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("bad status wire %s: %v", raw, err)
	}
	if !resp.OK {
		t.Fatalf("status not ok: %s", raw)
	}
	if resp.Data.Device != a.cfg.DeviceID {
		t.Errorf("device = %q, want %q", resp.Data.Device, a.cfg.DeviceID)
	}
	if resp.Data.TakenOver {
		t.Error("fresh agent must not report taken_over")
	}
	if fd, ok := resp.Data.FDs["bus"]; !ok || fd != -1 {
		t.Errorf("inherited_fds[bus] = %d,%v — want the board's -1", fd, ok)
	}
}

// TRLC-LINKS: REQ-DSO-115
func TestLogsHandler(t *testing.T) {
	a := testAgent(t)
	logDir := a.cfg.LogDir()
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "agent.log"), []byte("agent says hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "boot.log"), []byte("0123456789boot!\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp := a.Dispatch([]byte(`{"cmd":"logs"}`))
	if !resp.OK {
		t.Fatalf("logs: %s", resp.Err)
	}
	d := mustData[struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}](t, resp)
	if !strings.Contains(d.Text, "agent says hi") {
		t.Errorf("default logs = %q", d.Text)
	}

	resp = a.Dispatch([]byte(`{"cmd":"logs","args":{"file":"boot","tail":6}}`))
	d = mustData[struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}](t, resp)
	if d.Text != "boot!\n" {
		t.Errorf("boot tail = %q, want the last 6 bytes", d.Text)
	}

	resp = a.Dispatch([]byte(`{"cmd":"logs","args":{"file":"/definitely/not/here"}}`))
	if resp.OK {
		t.Error("missing log file must error")
	}
}

// TRLC-LINKS: REQ-DSO-115
func TestExecHandler(t *testing.T) {
	a := testAgent(t)

	resp := a.Dispatch([]byte(`{"cmd":"exec","args":{"argv":["/bin/echo","hi"]}}`))
	if !resp.OK {
		t.Fatalf("exec echo: %s", resp.Err)
	}
	d := mustData[struct {
		Exit   int    `json:"exit"`
		Output string `json:"output"`
	}](t, resp)
	if d.Exit != 0 || d.Output != "hi\n" {
		t.Errorf("exec = %+v", d)
	}

	resp = a.Dispatch([]byte(`{"cmd":"exec","args":{"argv":[]}}`))
	if resp.OK || !strings.Contains(resp.Err, "empty argv") {
		t.Errorf("empty argv: %+v", resp)
	}

	// Failing command: the envelope must carry BOTH the error and the exit
	// data (otactl shows the exit code even on failure).
	resp = a.Dispatch([]byte(`{"cmd":"exec","args":{"argv":["/bin/sh","-c","exit 4"]}}`))
	if resp.OK {
		t.Fatal("exit 4 should not be ok")
	}
	fail := mustData[struct {
		Exit int `json:"exit"`
	}](t, resp)
	if fail.Exit != 4 {
		t.Errorf("exit = %d, want 4 alongside err %q", fail.Exit, resp.Err)
	}
}

// TRLC-LINKS: REQ-DSO-115
func TestShHandler(t *testing.T) {
	a := testAgent(t)
	resp := a.Dispatch([]byte(`{"cmd":"sh","args":{"script":"printf abc"}}`))
	if !resp.OK {
		t.Fatalf("sh: %s", resp.Err)
	}
	d := mustData[struct {
		Output string `json:"output"`
	}](t, resp)
	if d.Output != "abc" {
		t.Errorf("output = %q", d.Output)
	}
	resp = a.Dispatch([]byte(`{"cmd":"sh","args":{"script":"   "}}`))
	if resp.OK || !strings.Contains(resp.Err, "empty script") {
		t.Errorf("empty script: %+v", resp)
	}
}

// TRLC-LINKS: REQ-DSO-116
func TestGetHandler(t *testing.T) {
	a := testAgent(t)
	path := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp := a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"get","args":{"path":%q,"offset":2,"len":4}}`, path)))
	if !resp.OK {
		t.Fatalf("get: %s", resp.Err)
	}
	d := mustData[struct {
		Data   string `json:"data"`
		Offset int64  `json:"offset"`
		EOF    bool   `json:"eof"`
		Size   int64  `json:"size"`
	}](t, resp)
	raw, _ := base64.StdEncoding.DecodeString(d.Data)
	if string(raw) != "2345" || d.EOF || d.Size != 10 || d.Offset != 2 {
		t.Errorf("get mid-file = %+v (%q)", d, raw)
	}

	resp = a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"get","args":{"path":%q,"offset":8,"len":4}}`, path)))
	tail := mustData[struct {
		Data string `json:"data"`
		EOF  bool   `json:"eof"`
	}](t, resp)
	raw, _ = base64.StdEncoding.DecodeString(tail.Data)
	if string(raw) != "89" || !tail.EOF {
		t.Errorf("get tail = %+v (%q)", tail, raw)
	}

	resp = a.Dispatch([]byte(`{"cmd":"get","args":{"path":"/definitely/not/here"}}`))
	if resp.OK {
		t.Error("get of a missing file must error")
	}
}

// TRLC-LINKS: REQ-DSO-106
func TestPutHandlersRejectBadInput(t *testing.T) {
	a := testAgent(t)

	resp := a.Dispatch([]byte(`{"cmd":"put.begin","args":{"dest":"relative/path","size":10}}`))
	if resp.OK || !strings.Contains(resp.Err, "absolute") {
		t.Errorf("relative dest: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"put.begin","args":{}}`))
	if resp.OK || !strings.Contains(resp.Err, "dest required") {
		t.Errorf("missing dest: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"put.chunk","args":{"id":"up-nope","data":"aGk=","offset":0}}`))
	if resp.OK || !strings.Contains(resp.Err, "unknown session") {
		t.Errorf("unknown session: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"put.commit","args":{"id":"up-nope"}}`))
	if resp.OK || !strings.Contains(resp.Err, "unknown session") {
		t.Errorf("commit unknown session: %+v", resp)
	}

	// Bad base64 on a real session must fail the chunk, not the agent.
	dest := filepath.Join(t.TempDir(), "x.bin")
	resp = a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"put.begin","args":{"dest":%q}}`, dest)))
	if !resp.OK {
		t.Fatalf("put.begin: %s", resp.Err)
	}
	id := mustData[struct {
		ID string `json:"id"`
	}](t, resp).ID
	resp = a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"put.chunk","args":{"id":%q,"data":"!!not-base64!!","offset":0}}`, id)))
	if resp.OK || !strings.Contains(resp.Err, "base64") {
		t.Errorf("bad base64: %+v", resp)
	}
}

// TRLC-LINKS: REQ-DSO-118, REQ-DSO-029
func TestAppUpdateInstallsIntoInactiveSlot(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	src := filepath.Join(t.TempDir(), "newapp")
	payload := []byte("#!/bin/sh\nexit 0\n")
	if err := os.WriteFile(src, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	sum, err := slots.FileSHA256(src)
	if err != nil {
		t.Fatal(err)
	}

	// Active defaults to A, so the update must land in B and flip active.
	resp := a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"app.update","args":{"src":%q,"sha256":%q}}`, src, sum)))
	if !resp.OK {
		t.Fatalf("app.update: %s", resp.Err)
	}
	d := mustData[struct {
		Slot   string `json:"slot"`
		SHA    string `json:"sha256"`
		Active string `json:"active"`
	}](t, resp)
	if d.Slot != slots.SlotB || d.Active != slots.SlotB || d.SHA != sum {
		t.Errorf("app.update = %+v", d)
	}
	if got := a.store.Active(); got != slots.SlotB {
		t.Errorf("active = %s, want B", got)
	}
	b, _ := os.ReadFile(a.store.BinPath(slots.SlotB))
	if string(b) != string(payload) {
		t.Error("installed binary does not match the source")
	}

	// sha mismatch must refuse before touching anything.
	resp = a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"app.update","args":{"src":%q,"sha256":"00"}}`, src)))
	if resp.OK || !strings.Contains(resp.Err, "sha256 mismatch") {
		t.Errorf("sha mismatch: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"app.update","args":{}}`))
	if resp.OK || !strings.Contains(resp.Err, "src required") {
		t.Errorf("missing src: %+v", resp)
	}
}

// TRLC-LINKS: REQ-DSO-118
func TestAppActivate(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()

	resp := a.Dispatch([]byte(`{"cmd":"app.activate","args":{"slot":"B"}}`))
	if resp.OK || !strings.Contains(resp.Err, "no binary") {
		t.Errorf("activating an empty slot: %+v", resp)
	}

	writeSlotBinary(t, a, slots.SlotB, "exit 0")
	// Lower-case + padded input must normalize.
	resp = a.Dispatch([]byte(`{"cmd":"app.activate","args":{"slot":" b "}}`))
	if !resp.OK {
		t.Fatalf("app.activate: %s", resp.Err)
	}
	if got := a.store.Active(); got != slots.SlotB {
		t.Errorf("active = %s, want B", got)
	}
}

// agent.update's happy path exits the process by design (startup.sh respawns
// the new slot) — only its refusal gates are testable in-process.
// TRLC-LINKS: REQ-DSO-119, REQ-DSO-029
func TestAgentUpdateRefusalGates(t *testing.T) {
	a := testAgent(t)
	resp := a.Dispatch([]byte(`{"cmd":"agent.update","args":{}}`))
	if resp.OK || !strings.Contains(resp.Err, "src required") {
		t.Errorf("missing src: %+v", resp)
	}
	src := filepath.Join(t.TempDir(), "agent-new")
	if err := os.WriteFile(src, []byte("elf-ish"), 0o755); err != nil {
		t.Fatal(err)
	}
	resp = a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"agent.update","args":{"src":%q,"sha256":"00"}}`, src)))
	if resp.OK || !strings.Contains(resp.Err, "sha256 mismatch") {
		t.Errorf("sha mismatch: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"agent.update","args":{"src":"/definitely/not/here","sha256":"00"}}`))
	if resp.OK {
		t.Errorf("missing src file: %+v", resp)
	}
}

// TRLC-LINKS: REQ-DSO-121
func TestRebootRequiresConfirm(t *testing.T) {
	a := testAgent(t)
	resp := a.Dispatch([]byte(`{"cmd":"reboot"}`))
	if resp.OK || !strings.Contains(resp.Err, "confirm") {
		t.Errorf("reboot without confirm: %+v", resp)
	}
}

// TRLC-LINKS: REQ-DSO-117
func TestAppLifecycleHandlersDriveSupervisor(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init() // no slot binaries: the supervisor only idles
	go a.superviseLoop()
	defer a.Stop()

	// Not taken over: start/restart are refused, stop is always allowed.
	resp := a.Dispatch([]byte(`{"cmd":"app.start"}`))
	if resp.OK || !strings.Contains(resp.Err, "not taken over") {
		t.Errorf("app.start before takeover: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"app.restart"}`))
	if resp.OK || !strings.Contains(resp.Err, "not taken over") {
		t.Errorf("app.restart before takeover: %+v", resp)
	}
	resp = a.Dispatch([]byte(`{"cmd":"app.stop"}`))
	if !resp.OK {
		t.Fatalf("app.stop: %s", resp.Err)
	}
	if !pausedOf(a) {
		t.Error("app.stop must pause the supervisor")
	}

	// Taken over (state only; no factory process involved): start resumes.
	if err := a.st.update(func(s *State) { s.TakenOver = true }); err != nil {
		t.Fatal(err)
	}
	resp = a.Dispatch([]byte(`{"cmd":"app.start"}`))
	if !resp.OK {
		t.Fatalf("app.start: %s", resp.Err)
	}
	if pausedOf(a) {
		t.Error("app.start must resume the supervisor")
	}
	resp = a.Dispatch([]byte(`{"cmd":"app.restart"}`))
	if !resp.OK {
		t.Fatalf("app.restart: %s", resp.Err)
	}
}

// An update without its checksum, or with the wrong one, is refused and the
// active slot stays as it was.
// TRLC-LINKS: REQ-DSO-118
func TestAppUpdateNeedsItsChecksum(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	src := filepath.Join(t.TempDir(), "newapp")
	if err := os.WriteFile(src, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{
		fmt.Sprintf(`{"src":%q}`, src),
		fmt.Sprintf(`{"src":%q,"sha256":"%064d"}`, src, 0),
	} {
		resp := a.Dispatch([]byte(`{"cmd":"app.update","args":` + args + `}`))
		if resp.OK {
			t.Errorf("app.update %s was taken", args)
		}
		if got := a.store.Active(); got != slots.SlotA {
			t.Errorf("after %s active = %s, want A", args, got)
		}
	}
}

// A second update before the first has proved itself would overwrite the
// slot a crash loop rolls back to: it is refused, and taken again once the
// active slot is confirmed or the confirmed one is active.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-028
func TestAppUpdateSparesTheConfirmedSlot(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotA, "exit 0 # good")
	if err := a.store.SetConfirmed(slots.SlotA); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "newapp")
	if err := os.WriteFile(src, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, _ := slots.FileSHA256(src)
	update := func() Response {
		return a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"app.update","args":{"src":%q,"sha256":%q}}`, src, sum)))
	}
	good, _ := slots.FileSHA256(a.store.BinPath(slots.SlotA))
	if resp := update(); !resp.OK {
		t.Fatal(resp.Err)
	}
	if resp := update(); resp.OK || !strings.Contains(resp.Err, "activate A first") {
		t.Errorf("an update over the confirmed slot: %+v", resp)
	}
	if now, _ := slots.FileSHA256(a.store.BinPath(slots.SlotA)); now != good || a.store.Active() != slots.SlotB {
		t.Errorf("slot A changed: %v, active %s", now != good, a.store.Active())
	}
	if resp := a.Dispatch([]byte(`{"cmd":"app.activate","args":{"slot":"A"}}`)); !resp.OK {
		t.Fatal(resp.Err)
	}
	if resp := update(); !resp.OK || a.store.Active() != slots.SlotB {
		t.Errorf("after activate A: %+v", resp)
	}
	if err := a.store.SetConfirmed(slots.SlotB); err != nil {
		t.Fatal(err)
	}
	if resp := update(); !resp.OK || a.store.Active() != slots.SlotA {
		t.Errorf("after B is confirmed: %+v", resp)
	}
}

// With nothing confirmed an update does not overwrite an app that may be the
// only good one. The way out needs no hand: the running app is confirmed, or
// fails and gives way, and then its own slot is the free one.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-028
func TestAppUpdateWithNothingConfirmed(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	if err := a.st.update(func(s *State) { s.TakenOver = true }); err != nil {
		t.Fatal(err)
	}
	a.ctl = make(chan ctlMsg) // no supervisor runs: the restart is answered here
	go func() {
		for m := range a.ctl {
			m.reply <- nil
		}
	}()
	defer close(a.ctl)
	src := filepath.Join(t.TempDir(), "newapp")
	if err := os.WriteFile(src, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, _ := slots.FileSHA256(src)
	update := func() Response {
		return a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"app.update","args":{"src":%q,"sha256":%q}}`, src, sum)))
	}
	writeSlotBinary(t, a, slots.SlotA, "exit 0 # good, never recorded")
	good, _ := slots.FileSHA256(a.store.BinPath(slots.SlotA))
	if resp := update(); !resp.OK || a.store.Active() != slots.SlotB {
		t.Fatalf("an update into the empty slot: %+v", resp)
	}
	resp := update()
	if now, _ := slots.FileSHA256(a.store.BinPath(slots.SlotA)); resp.OK || now != good || !strings.Contains(resp.Err, "only good one") {
		t.Fatalf("an update over the only good app: %+v, changed %v", resp, now != good)
	}
	for range a.cfg.MaxFails {
		a.bumpFail("crash")
	}
	a.rollbackIfNeeded(slots.SlotB)
	if resp := update(); !resp.OK || a.store.Active() != slots.SlotB {
		t.Errorf("an update over the app that failed: %+v", resp)
	}
}

// A confirmed pointer on an empty slot (a stick laid out without an app) does
// not vouch for the app installed there next.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-028
func TestAnEmptyConfirmedSlotVouchesForNothing(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotB, "exit 0")
	_ = a.store.SetActive(slots.SlotB)
	_ = a.store.SetConfirmed(slots.SlotA)
	src := filepath.Join(t.TempDir(), "newapp")
	if err := os.WriteFile(src, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, _ := slots.FileSHA256(src)
	resp := a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"app.update","args":{"src":%q,"sha256":%q}}`, src, sum)))
	if got := a.store.Confirmed(); !resp.OK || got != "" {
		t.Errorf("%+v, confirmed %q", resp, got)
	}
}

// One update at a time: a second one that comes while a slot is being
// written changes nothing, and after an agent update the slots stay as they
// are until the agent has gone.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-119
func TestTwoUpdatesAtOnce(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	writeSlotBinary(t, a, slots.SlotB, "exit 0")
	if err := os.MkdirAll(a.cfg.OTADir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "new")
	if err := os.WriteFile(src, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, _ := slots.FileSHA256(src)
	args := fmt.Sprintf(`"args":{"src":%q,"sha256":%q,"slot":"B"}}`, src, sum)
	refused := func(when string) {
		t.Helper()
		for _, cmd := range []string{"app.update", "app.activate", "agent.update"} {
			if resp := a.Dispatch([]byte(`{"cmd":"` + cmd + `",` + args)); resp.OK || !strings.Contains(resp.Err, "another update") {
				t.Errorf("%s %s: %+v", cmd, when, resp)
			}
		}
		if a.store.Active() != slots.SlotA {
			t.Errorf("active %s %s", a.store.Active(), when)
		}
	}
	a.updMu.Lock()
	refused("while a slot is written")
	a.updMu.Unlock()

	exitCh := captureExit(t)
	if resp := a.Dispatch([]byte(`{"cmd":"agent.update",` + args)); !resp.OK {
		t.Fatal(resp.Err)
	}
	refused("while the agent leaves")
	waitExit(t, exitCh)
}

// imagerBoard is a fake board that names its programs.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-119
type imagerBoard struct {
	*fakeBoard
	app, agent string
}

// TRLC-LINKS: REQ-DSO-118, REQ-DSO-119
func (b imagerBoard) Images() (app, agent string) { return b.app, b.agent }

// On a board that names its programs an update is taken only when it is one:
// another scope's app, the agent sent as the app, and a file that is no
// program at all are refused before a slot is written.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-119
func TestAnotherScopesImageIsRefused(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	info, err := buildinfo.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	text := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(text, []byte("no program"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := testAgent(t)
	_ = a.store.Init()
	fake, ok := a.board.(*fakeBoard)
	if !ok {
		t.Fatalf("board is a %T", a.board)
	}
	send := func(cmd, file string) Response {
		sum, _ := slots.FileSHA256(file)
		return a.Dispatch([]byte(fmt.Sprintf(`{"cmd":%q,"args":{"src":%q,"sha256":%q}}`, cmd, file, sum)))
	}
	a.board = imagerBoard{fake, "example.org/other/app", "example.org/other/agent"}
	for _, cmd := range []string{"app.update", "agent.update"} {
		for _, file := range []string{self, text} {
			if resp := send(cmd, file); resp.OK || !strings.Contains(resp.Err, "example.org/other") {
				t.Errorf("%s with %s: %+v", cmd, filepath.Base(file), resp)
			}
		}
	}
	if a.store.HasBinary(slots.SlotB) || a.store.Active() != slots.SlotA {
		t.Error("a refused image reached a slot")
	}
	a.board = imagerBoard{fake, info.Path, "example.org/other/agent"}
	if resp := send("app.update", self); !resp.OK {
		t.Errorf("the board's own app: %s", resp.Err)
	}
}

// A command that leaves a child behind with its output open answers once the
// command itself has ended, also past its time limit.
// TRLC-LINKS: REQ-DSO-115
func TestACommandsBackgroundChildDoesNotHoldTheCall(t *testing.T) {
	a := testAgent(t)
	for _, c := range []struct {
		name, args string
		ok         bool
	}{
		{"left behind", `{"script":"echo started; sleep 20 &"}`, true},
		{"past the limit", `{"script":"echo started; sleep 20; true","timeout_s":1}`, false},
	} {
		start := time.Now()
		resp := a.Dispatch([]byte(`{"cmd":"sh","args":` + c.args + `}`))
		if ran := time.Since(start); ran > 10*time.Second {
			t.Errorf("%s: answered after %s", c.name, ran)
		}
		d := mustData[struct {
			Output string `json:"output"`
		}](t, resp)
		if resp.OK != c.ok || d.Output != "started\n" {
			t.Errorf("%s: %+v, output %q", c.name, resp, d.Output)
		}
	}
}

// A panic in an update does not keep the next ones out.
// TRLC-LINKS: REQ-DSO-113, REQ-DSO-119
func TestAPanicInAnUpdateLetsTheNextOneIn(t *testing.T) {
	a := testAgent(t)
	src := filepath.Join(t.TempDir(), "new")
	if err := os.WriteFile(src, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, _ := slots.FileSHA256(src)
	req := []byte(fmt.Sprintf(`{"cmd":"agent.update","args":{"src":%q,"sha256":%q}}`, src, sum))
	a.setEventFn(func(string, map[string]any) { panic("event") })
	if resp := a.Dispatch(req); resp.OK || !strings.Contains(resp.Err, "panic") {
		t.Fatalf("%+v", resp)
	}
	if !a.updMu.TryLock() {
		t.Fatal("the update that panicked holds the lock")
	}
	a.updMu.Unlock()
}

// An update leaves no upload in the staging area, whether it was taken or
// refused; one that is refused because another runs leaves it, as it may be
// the other's.
// TRLC-LINKS: REQ-DSO-106, REQ-DSO-118, REQ-DSO-119
func TestAnUpdateRemovesItsUpload(t *testing.T) {
	a := testAgent(t)
	_ = a.store.Init()
	src := filepath.Join(a.store.StagingDir(), "app.upload")
	for _, c := range []struct {
		name           string
		sum            string
		busy, ok, left bool
	}{
		{name: "taken", ok: true},
		{name: "wrong sum", sum: strings.Repeat("0", 64)},
		{name: "another update", busy: true, left: true},
	} {
		if err := os.WriteFile(src, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if c.sum == "" {
			c.sum, _ = slots.FileSHA256(src)
		}
		if c.busy {
			a.updMu.Lock()
		}
		resp := a.Dispatch([]byte(fmt.Sprintf(`{"cmd":"app.update","args":{"src":%q,"sha256":%q}}`, src, c.sum)))
		if c.busy {
			a.updMu.Unlock()
		}
		if _, err := os.Stat(src); resp.OK != c.ok || (err == nil) != c.left {
			t.Errorf("%s: %+v, upload left: %v", c.name, resp, err == nil)
		}
	}
}
