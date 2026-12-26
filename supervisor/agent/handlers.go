// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/supervisor/slots"
)

var handlers = map[string]handlerFn{}

// keySlot and keySHA256 are the reply and event keys several handlers share,
// which host tools read.
const (
	keySlot   = "slot"
	keySHA256 = "sha256"
)

// osExit is os.Exit behind a var so the agent.update/agent.restart happy
// paths are testable in-process; production behavior is identical.
var osExit = os.Exit

// TRLC-LINKS: REQ-DSO-113
func register(cmd string, fn handlerFn) { handlers[cmd] = fn }

// TRLC-LINKS: REQ-DSO-113
func init() {
	register("help", hHelp)
	register("ping", hPing)
	register("status", hStatus)
	register("logs", hLogs)
	register("exec", hExec)
	register("sh", hSh)

	// file transfer (chunked)
	register("put.begin", hPutBegin)
	register("put.chunk", hPutChunk)
	register("put.commit", hPutCommit)
	register("get", hGet)

	// app lifecycle + OTA
	register("app.start", hAppStart)
	register("app.stop", hAppStop)
	register("app.restart", hAppRestart)
	register("app.update", hAppUpdate)
	register("app.activate", hAppActivate)

	// agent lifecycle + OTA
	register("agent.update", hAgentUpdate)
	register("agent.restart", hAgentRestart)

	// takeover / recovery
	register("takeover", hTakeover)
	register("untakeover", hUntakeover)
	register("probe", hProbe)
	register("reboot", hReboot)
}

// TRLC-LINKS: REQ-DSO-113
func hHelp(a *Agent, _ json.RawMessage) (any, error) {
	cmds := make([]string, 0, len(handlers))
	for k := range handlers {
		cmds = append(cmds, k)
	}
	sort.Strings(cmds)
	return map[string]any{"commands": cmds, "device": a.cfg.DeviceID}, nil
}

// TRLC-LINKS: REQ-DSO-114
func hPing(a *Agent, _ json.RawMessage) (any, error) {
	return map[string]any{"device": a.cfg.DeviceID, "time_unix": time.Now().Unix(), "agent_slot": a.AgentSlot()}, nil
}

// TRLC-LINKS: REQ-DSO-114
func hStatus(a *Agent, _ json.RawMessage) (any, error) { return a.status(), nil }

// TRLC-LINKS: REQ-DSO-115
func hLogs(a *Agent, args json.RawMessage) (any, error) {
	p, _ := decodeArgs[struct {
		File string `json:"file"` // "agent" | "boot" | absolute path
		Tail int    `json:"tail"` // last N bytes (default 8192)
	}](args)
	path := ""
	switch p.File {
	case "", "agent":
		path = filepath.Join(a.cfg.LogDir(), "agent.log")
	case "boot":
		path = filepath.Join(a.cfg.LogDir(), "boot.log")
	default:
		path = p.File
	}
	n := p.Tail
	if n <= 0 {
		n = 8192
	}
	b, err := tailFile(path, n)
	if err != nil {
		return nil, err
	}
	return map[string]any{"path": path, "text": string(b)}, nil
}

// TRLC-LINKS: REQ-DSO-115
func hExec(_ *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Argv    []string `json:"argv"`
		Dir     string   `json:"dir"`
		Timeout int      `json:"timeout_s"`
	}](args)
	if err != nil {
		return nil, err
	}
	if len(p.Argv) == 0 {
		return nil, errors.New("exec: empty argv")
	}
	to := time.Duration(p.Timeout) * time.Second
	if to <= 0 {
		to = 30 * time.Second
	}
	out, code, err := runArgv(p.Argv, p.Dir, to)
	return map[string]any{"exit": code, "output": string(out)}, err
}

// TRLC-LINKS: REQ-DSO-115
func hSh(_ *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Script  string `json:"script"`
		Timeout int    `json:"timeout_s"`
	}](args)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Script) == "" {
		return nil, errors.New("sh: empty script")
	}
	to := time.Duration(p.Timeout) * time.Second
	if to <= 0 {
		to = 30 * time.Second
	}
	out, err := RunShell(p.Script, to)
	return map[string]any{"output": string(out)}, err
}

// ---- file transfer ---------------------------------------------------------

// TRLC-LINKS: REQ-DSO-106
func hPutBegin(a *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Dest string `json:"dest"`
		Size int64  `json:"size"`
		SHA  string `json:"sha256"`
		Mode uint32 `json:"mode"`
	}](args)
	if err != nil {
		return nil, err
	}
	if p.Dest == "" {
		return nil, errors.New("put.begin: dest required")
	}
	id, err := a.newUpload(p.Dest, p.Size, p.SHA, p.Mode)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id}, nil
}

// TRLC-LINKS: REQ-DSO-106
func hPutChunk(a *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		ID     string `json:"id"`
		Data   []byte `json:"data"` // base64, decoded by encoding/json without a string copy
		Offset int64  `json:"offset"`
	}](args)
	if err != nil {
		return nil, fmt.Errorf("put.chunk: %w", err)
	}
	n, err := a.writeUpload(p.ID, p.Offset, p.Data)
	return map[string]any{"written": n}, err
}

// TRLC-LINKS: REQ-DSO-106
func hPutCommit(a *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		ID string `json:"id"`
	}](args)
	if err != nil {
		return nil, err
	}
	path, sum, err := a.commitUpload(p.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"path": path, keySHA256: sum}, nil
}

// TRLC-LINKS: REQ-DSO-116
func hGet(_ *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Path   string `json:"path"`
		Offset int64  `json:"offset"`
		Len    int    `json:"len"`
	}](args)
	if err != nil {
		return nil, err
	}
	n := p.Len
	if n <= 0 || n > 512*1024 {
		n = 256 * 1024
	}
	f, err := os.Open(p.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	buf := make([]byte, n)
	m, err := f.ReadAt(buf, p.Offset)
	eof := errors.Is(err, io.EOF)
	if err != nil && !eof {
		return nil, err // a stick that fails in the middle is not the file's end
	}
	return map[string]any{
		"data":   buf[:m], // encoding/json writes []byte as standard base64
		"offset": p.Offset,
		"eof":    eof,
		"size":   fi.Size(),
	}, nil
}

// ---- app lifecycle ---------------------------------------------------------

// TRLC-LINKS: REQ-DSO-117
func hAppStart(a *Agent, _ json.RawMessage) (any, error) {
	if !a.st.get().TakenOver {
		return nil, errors.New("not taken over — the factory app owns the instrument; run takeover first")
	}
	a.clearFails()
	return map[string]any{"ok": true}, a.ctlRequest(opStart, 5*time.Second)
}

// TRLC-LINKS: REQ-DSO-117
func hAppStop(a *Agent, _ json.RawMessage) (any, error) {
	return map[string]any{"ok": true}, a.ctlRequest(opStop, 8*time.Second)
}

// TRLC-LINKS: REQ-DSO-117
func hAppRestart(a *Agent, _ json.RawMessage) (any, error) {
	if !a.st.get().TakenOver {
		return nil, errors.New("not taken over")
	}
	return map[string]any{"ok": true}, a.ctlRequest(opRestart, 8*time.Second)
}

// errUpdating refuses a slot change while another one runs.
var errUpdating = errors.New("another update is running: try again when it is done")

// hAppUpdate installs a staged/uploaded binary into the INACTIVE slot, points
// active at it, and restarts. Stable run confirms it; crash-loop rolls back.
// While the active slot is not confirmed the other one is what a crash loop
// rolls back to, and an update is refused (spareSlot).
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-029
func hAppUpdate(a *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Src string `json:"src"` // path on device (usually a committed upload)
		SHA string `json:"sha256"`
	}](args)
	if err != nil {
		return nil, err
	}
	if p.Src == "" {
		return nil, errors.New("app.update: src required")
	}
	if !a.updMu.TryLock() {
		return nil, errUpdating
	}
	defer a.updMu.Unlock()
	defer a.dropStaged(p.Src)
	if err := checkImage("app.update", p.Src, p.SHA); err != nil {
		return nil, err
	}
	if im, ok := a.board.(Imager); ok {
		app, _ := im.Images()
		if err := checkProgram("app.update", p.Src, app); err != nil {
			return nil, err
		}
	}
	target := slots.Other(a.store.Active())
	if err := a.spareSlot(target); err != nil {
		return nil, err
	}
	sum, err := a.store.Install(target, p.Src)
	if err != nil {
		return nil, err
	}
	a.appMu.Lock()
	delete(a.failed, target)
	a.appMu.Unlock()
	// The slot copy is read back before it becomes current: a write that
	// went wrong leaves the active slot as it was.
	if err := checkImage("app.update", a.store.BinPath(target), p.SHA); err != nil {
		return nil, err
	}
	if err := a.store.SetActive(target); err != nil {
		return nil, err
	}
	a.clearFails()
	a.event("app.update", map[string]any{keySlot: target, keySHA256: sum})
	// Restart if running/taken over so the new slot launches now.
	if a.st.get().TakenOver {
		_ = a.ctlRequest(opRestart, 8*time.Second)
	}
	return map[string]any{keySlot: target, keySHA256: sum, "active": target}, nil
}

// spareSlot reports why an update may not overwrite target, the slot that is
// not active: it is the confirmed one, or none is confirmed yet and target may
// be the only good one. The second ends by itself: the running app is confirmed
// or fails and gives way to target. In coexist mode no app runs to be judged.
// A confirmed pointer that names an empty slot (a stick laid out without an
// app) is dropped, as it would vouch for what is installed next.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-029
func (a *Agent) spareSlot(target string) error {
	active, confirmed := a.store.Active(), a.store.Confirmed()
	switch {
	case !a.store.HasBinary(target):
		if target == confirmed {
			return a.store.DropConfirmed()
		}
	case target == confirmed:
		return fmt.Errorf("app.update: slot %s is not confirmed yet and slot %s is the only app known to be good: wait until slot %s has run healthy for %s, or activate %s first",
			active, target, active, a.cfg.Stable, target)
	case confirmed == "" && a.st.get().TakenOver && a.store.HasBinary(active) && !a.hasFailed(target):
		return fmt.Errorf("app.update: no app is confirmed yet and slot %s may hold the only good one: wait until slot %s has run healthy for %s, or has failed and given way to slot %s (app.start if it is stopped)",
			target, active, a.cfg.Stable, target)
	}
	return nil
}

// TRLC-LINKS: REQ-DSO-118
func hAppActivate(a *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Slot string `json:"slot"`
	}](args)
	if err != nil {
		return nil, err
	}
	if !a.updMu.TryLock() {
		return nil, errUpdating
	}
	defer a.updMu.Unlock()
	p.Slot = strings.ToUpper(strings.TrimSpace(p.Slot))
	if !a.store.HasBinary(p.Slot) {
		return nil, fmt.Errorf("app.activate: slot %q has no binary", p.Slot)
	}
	if err := a.store.SetActive(p.Slot); err != nil {
		return nil, err
	}
	a.clearFails()
	if a.st.get().TakenOver {
		_ = a.ctlRequest(opRestart, 8*time.Second)
	}
	return map[string]any{"active": p.Slot}, nil
}

// ---- agent self-update -----------------------------------------------------

// hAgentUpdate writes the new agent binary into the INACTIVE agent slot,
// flips agent.active, and re-execs the boot loop by exiting cleanly. The
// startup.sh A/B agent loop then launches the new slot; if it crash-loops
// under STABLE seconds it reverts to the confirmed slot (spec/startup.sh).
// The running app is left alive and re-adopted by the new agent.
// TRLC-LINKS: REQ-DSO-119, REQ-DSO-029
func hAgentUpdate(a *Agent, args json.RawMessage) (any, error) {
	p, err := decodeArgs[struct {
		Src string `json:"src"`
		SHA string `json:"sha256"`
	}](args)
	if err != nil {
		return nil, err
	}
	if p.Src == "" {
		return nil, errors.New("agent.update: src required")
	}
	if !a.updMu.TryLock() {
		return nil, errUpdating
	}
	leaving := false
	defer func() {
		if !leaving { // else kept: the agent is about to exit
			a.updMu.Unlock()
		}
	}()
	defer a.dropStaged(p.Src)
	if err := checkImage("agent.update", p.Src, p.SHA); err != nil {
		return nil, err
	}
	if im, ok := a.board.(Imager); ok {
		_, agent := im.Images()
		if err := checkProgram("agent.update", p.Src, agent); err != nil {
			return nil, err
		}
	}
	cur := a.AgentSlot()
	target, targetPath := "B", a.cfg.AgentB
	if cur == "B" {
		target, targetPath = "A", a.cfg.AgentA
	}
	proven := time.Since(a.started) >= agentProven
	if err := a.confirmSelf(cur, target, proven); err != nil {
		return nil, err
	}
	sum, err := copyExecFile(p.Src, targetPath)
	if err != nil {
		return nil, err
	}
	if err := checkImage("agent.update", targetPath, p.SHA); err != nil {
		return nil, err
	}
	if err := slots.WriteText(a.cfg.AgentActive, target+"\n"); err != nil {
		return nil, err
	}
	a.mark(updatedFile, target)
	a.event("agent.update", map[string]any{"from": cur, "to": target, keySHA256: sum, "path": targetPath})
	// Exit cleanly after replying; the startup.sh loop respawns the new slot.
	leaving = true
	go func() {
		time.Sleep(750 * time.Millisecond)
		a.log.Printf("agent.update: exiting to hand off to slot %s", target)
		if !proven {
			// Deliberate exit, not a crash for the respawn loop. After a proven
			// run it is left out: the loop then confirms this slot, the one it
			// must come back to, before it starts the new one.
			a.mark(intentFile, "update")
		}
		a.Stop()
		osExit(0)
	}()
	return map[string]any{"active_agent": target, keySHA256: sum, "note": "agent exiting; startup.sh will launch the new slot"}, nil
}

// agentProven is the run after which this agent counts as good: twice the
// boot script's stable time.
const agentProven = time.Minute

// confirmSelf makes the running agent's slot the one the boot script goes
// back to before target is overwritten. The script itself confirms a slot
// only when its agent exits, so target may be the confirmed slot however long
// this agent has run; one that has not proved itself refuses the update.
//
// Without the pointer the boot script takes A for the confirmed slot. That is
// where it goes back to, not a sign that A ever ran well: so an agent in A
// stores the pointer too before it overwrites an agent in B.
// TRLC-LINKS: REQ-DSO-119
func (a *Agent) confirmSelf(cur, target string, proven bool) error {
	b, _ := os.ReadFile(a.cfg.AgentConfirmed) // missing: nothing is confirmed
	confirmed := strings.TrimSpace(string(b))
	if confirmed != slots.SlotA && confirmed != slots.SlotB {
		confirmed = slots.SlotA
		if cur == slots.SlotA && fileExists(a.cfg.AgentB) {
			confirmed = target
		}
	}
	if target != confirmed {
		return nil
	}
	if cur != slots.SlotA && cur != slots.SlotB {
		return fmt.Errorf("agent.update: this agent runs from no slot and slot %s is the confirmed one", target)
	}
	if !proven {
		return fmt.Errorf("agent.update: the agent in slot %s has run for less than %s and slot %s may be the only good one: try again later", cur, agentProven, target)
	}
	return slots.WriteText(a.cfg.AgentConfirmed, cur+"\n")
}

// TRLC-LINKS: REQ-DSO-119
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TRLC-LINKS: REQ-DSO-119
func hAgentRestart(a *Agent, _ json.RawMessage) (any, error) {
	go func() {
		time.Sleep(500 * time.Millisecond)
		a.log.Printf("agent.restart requested")
		a.mark(intentFile, "restart") // deliberate exit — the respawn loop must not count it as a crash
		a.Stop()
		osExit(0)
	}()
	return map[string]any{"ok": true, "note": "agent exiting; startup.sh will respawn"}, nil
}

// ---- takeover / recovery ---------------------------------------------------

// TRLC-LINKS: REQ-DSO-027
func hTakeover(a *Agent, args json.RawMessage) (any, error) {
	opts, err := decodeArgs[TakeoverOpts](args)
	if err != nil {
		return nil, err
	}
	res := a.Takeover(opts)
	if !res.OK {
		return res, errors.New(res.Err)
	}
	return res, nil
}

// hUntakeover hands control back: stop+kill the supervised app, clear the
// persisted taken_over flag, and disarm the watchdog — so the next power-on
// boots the factory app normally (with the stick out). The factory app comes
// back only from a power-on: relaunched in place it does not drive the scope.
// TRLC-LINKS: REQ-DSO-120
func hUntakeover(a *Agent, _ json.RawMessage) (any, error) {
	_ = a.ctlRequest(opStop, 8*time.Second) // pause supervisor + terminate the app
	if err := a.st.update(func(s *State) { s.TakenOver = false; s.AutoTakeover = false }); err != nil {
		return nil, err
	}
	a.clearFails()
	a.wd.Disarm()
	a.event("untakeover", map[string]any{"note": "control released; power the scope off and on to bring the vendor app back"})
	return map[string]any{"taken_over": false, "watchdog_disarmed": true}, nil
}

// hProbe is the read-only first-session diagnostic: it never touches the bus
// unless asked, and never kills anything. It reports the device environment
// (via otactl probe) so the operator can confirm it before takeover.
// TRLC-LINKS: REQ-DSO-114
func hProbe(a *Agent, args json.RawMessage) (any, error) {
	p, _ := decodeArgs[struct {
		// opt-in: the board's safe plain register reads (the argument's name
		// is the wire protocol's, whatever bus the board has)
		ReadGpmc bool `json:"read_gpmc"`
	}](args)
	return a.Probe(p.ReadGpmc), nil
}

// TRLC-LINKS: REQ-DSO-121
func hReboot(_ *Agent, args json.RawMessage) (any, error) {
	p, _ := decodeArgs[struct {
		Confirm bool `json:"confirm"`
	}](args)
	if !p.Confirm {
		return nil, errors.New("reboot: pass confirm=true — note reboot is often a no-op on this unit; a wedge needs the external power plug")
	}
	out, err := RunShell("sync; (sleep 1; reboot) &", 5*time.Second)
	return map[string]any{"output": string(out)}, err
}

// The markers the agent leaves for the boot script, which removes both before
// it starts an agent.
const (
	// intentFile makes a deliberate exit (restart/update) not count as a crash,
	// so that it causes no A/B revert of a freshly activated slot.
	intentFile = "agent.intent"
	// updatedFile says that agent.active is an update's. The script goes on
	// with the agent it went back to when a stick took no write, although the
	// pointer still names the bad one; after an update into that same slot the
	// pointer reads no different. It says nothing about how the run is judged,
	// as the intent marker does.
	updatedFile = "agent.updated"
)

// mark leaves the marker file name for the boot script.
// TRLC-LINKS: REQ-DSO-119
func (a *Agent) mark(name, text string) {
	if err := os.WriteFile(filepath.Join(a.cfg.OTADir, name), []byte(text+"\n"), 0o600); err != nil {
		a.log.Printf("marker %s: %v", name, err)
	}
}

// checkProgram checks that file is a build of the main package want for this
// processor, by the build information the Go toolchain puts in every binary.
// It guards against the wrong file, not against a forged one.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-119
func checkProgram(op, file, want string) error {
	info, err := buildinfo.ReadFile(file)
	if err != nil {
		return fmt.Errorf("%s: %s is no build of %s: %w", op, filepath.Base(file), want, err)
	}
	arch := ""
	for _, s := range info.Settings {
		if s.Key == "GOARCH" {
			arch = s.Value
		}
	}
	if info.Path != want || arch != runtime.GOARCH {
		return fmt.Errorf("%s: this is %s for %s, not %s for %s: is it another scope's?", op, info.Path, arch, want, runtime.GOARCH)
	}
	return nil
}

// checkImage checks that file has the SHA-256 the update named. The sum is
// required: an update is installed only as the exact bytes its sender
// hashed. It guards against a transfer or a write going wrong; it is a plain
// checksum, the same on every unit, and proves nothing about who built the
// image.
// TRLC-LINKS: REQ-DSO-118, REQ-DSO-119
func checkImage(op, file, want string) error {
	if want == "" {
		return fmt.Errorf("%s: sha256 required", op)
	}
	got, err := slots.FileSHA256(file)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("%s: sha256 mismatch for %s (got %s)", op, file, got)
	}
	return nil
}
