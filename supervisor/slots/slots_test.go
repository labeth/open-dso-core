// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-SLOTS

package slots

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TRLC-LINKS: REQ-DSO-087
func mkbin(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TRLC-LINKS: REQ-DSO-087
func TestPointerDefaultsAndValidation(t *testing.T) {
	s := New(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if s.Active() != SlotA {
		t.Errorf("default active = %q, want A", s.Active())
	}
	if s.Confirmed() != "" {
		t.Errorf("confirmed without a pointer = %q, want none", s.Confirmed())
	}
	if err := s.SetActive("Z"); err == nil {
		t.Error("SetActive should reject invalid slot")
	}
	if err := s.SetActive(SlotB); err != nil {
		t.Fatal(err)
	}
	if s.Active() != SlotB {
		t.Errorf("active = %q after SetActive(B)", s.Active())
	}
	// A garbage pointer file falls back to the default.
	if err := os.WriteFile(filepath.Join(s.Root(), "active"), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.Active() != SlotA {
		t.Errorf("garbage pointer should default to A, got %q", s.Active())
	}
}

// TRLC-LINKS: REQ-DSO-087
func TestOther(t *testing.T) {
	if Other(SlotA) != SlotB || Other(SlotB) != SlotA {
		t.Fatal("Other() wrong")
	}
}

// TRLC-LINKS: REQ-DSO-087
func TestInstallAndStatus(t *testing.T) {
	s := New(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "app")
	mkbin(t, src, "BINARY-CONTENT")

	sum, err := s.Install(SlotB, src)
	if err != nil {
		t.Fatal(err)
	}
	if !s.HasBinary(SlotB) {
		t.Error("slot B should have a binary after install")
	}
	if s.HasBinary(SlotA) {
		t.Error("slot A should be empty")
	}
	got, err := FileSHA256(s.BinPath(SlotB))
	if err != nil || got != sum {
		t.Errorf("sha mismatch: install=%s file=%s err=%v", sum, got, err)
	}

	st := s.Status()
	if st.Binaries[SlotB] != sum {
		t.Errorf("status sha = %q, want %q", st.Binaries[SlotB], sum)
	}
	if _, ok := st.Binaries[SlotA]; ok {
		t.Error("status should not list empty slot A")
	}
}

// TRLC-LINKS: REQ-DSO-087
func TestHasBinaryRejectsEmpty(t *testing.T) {
	s := New(t.TempDir())
	_ = s.Init()
	// zero-byte file is not a valid binary
	mkbin(t, s.BinPath(SlotA), "")
	if s.HasBinary(SlotA) {
		t.Error("empty file should not count as a binary")
	}
}

// A file that cannot be read through has no hash: the error is returned, not
// the hash of what was read before it (a directory opens but fails to read).
// TRLC-LINKS: REQ-DSO-087, REQ-DSO-106
func TestFileSHA256ReportsAReadError(t *testing.T) {
	if sum, err := FileSHA256(t.TempDir()); err == nil {
		t.Fatalf("hashing a directory gave %s and no error", sum)
	}
}

// A pointer is synced before it is renamed into place: after a power cut it
// names the old slot or the new one, and is never empty. After the rename the
// file in place is synced, then its directory: on VFAT the entry's start
// cluster is written with the file, not with the directory.
// TRLC-LINKS: REQ-DSO-087
func TestAPointerIsSyncedBeforeItsRename(t *testing.T) {
	s := New(t.TempDir())
	if err := s.SetActive(SlotA); err != nil {
		t.Fatal(err)
	}
	var synced []string
	old := syncFile
	defer func() { syncFile = old }()
	syncFile = func(f *os.File) error {
		b, _ := os.ReadFile(f.Name())
		synced = append(synced, filepath.Base(f.Name())+"="+string(b)+" active="+s.Active())
		return old(f)
	}
	if err := s.SetActive(SlotB); err != nil {
		t.Fatal(err)
	}
	want := []string{"active.tmp=B\n active=A", "active=B\n" + " active=B", filepath.Base(s.Root()) + "= active=B"}
	if !slices.Equal(synced, want) {
		t.Errorf("synced %q, want %q", synced, want)
	}
	syncFile = func(*os.File) error { return errors.New("the stick is gone") }
	if err := s.SetActive(SlotA); err == nil || s.Active() != SlotB {
		t.Errorf("a pointer that did not reach the stick: %v, active %s", err, s.Active())
	}
}

// An installed program is on the stick when the update answers: written and
// synced beside its place, renamed, then synced in place with its directory.
// TRLC-LINKS: REQ-DSO-087, REQ-DSO-119
func TestAProgramIsSyncedInPlace(t *testing.T) {
	s := New(t.TempDir())
	src := filepath.Join(t.TempDir(), "new")
	if err := os.WriteFile(src, []byte("program"), 0o600); err != nil {
		t.Fatal(err)
	}
	var synced []string
	old := syncFile
	defer func() { syncFile = old }()
	syncFile = func(f *os.File) error {
		synced = append(synced, filepath.Base(f.Name()))
		return old(f)
	}
	if _, err := s.Install(SlotB, src); err != nil {
		t.Fatal(err)
	}
	if want := []string{"app.tmp", "app", "B"}; !slices.Equal(synced, want) {
		t.Errorf("synced %q, want %q", synced, want)
	}
}

// A pointer that is not what was written, although no write failed, is an
// error.
// TRLC-LINKS: REQ-DSO-087
func TestAPointerIsReadBack(t *testing.T) {
	s := New(t.TempDir())
	old := syncFile
	defer func() { syncFile = old }()
	syncFile = func(f *os.File) error { return os.Truncate(f.Name(), 0) }
	if err := s.SetConfirmed(SlotB); err == nil {
		t.Errorf("an empty pointer was taken for written; it reads %q", s.Confirmed())
	}
}
