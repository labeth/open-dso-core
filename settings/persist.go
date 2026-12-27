// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/labeth/open-dso-core/hal"
)

// FileKey is the persisted setup's key in a scope's settings store.
const FileKey = "scope-settings.json"

// MaxFileSize caps what the loader parses: a real setup is a few KB, and
// anything huge is not ours (and must not balloon the heap on a small
// board).
const MaxFileSize = 64 << 10

// Parse decodes and validates one setup, one of a 1.x brought to what its fields
// mean now (from1x). It never panics on hostile input;
// any structural problem is an error (the caller falls back to defaults).
// Value ranges are not checked here: Apply routes every value through the
// owning setter, which clamps.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func Parse(raw []byte) (Settings, error) {
	if len(raw) > MaxFileSize {
		return Settings{}, fmt.Errorf("settings: file too large (%d bytes)", len(raw))
	}
	if newer(raw, Version) {
		return Settings{}, ErrNewer
	}
	var d document
	if err := json.Unmarshal(bytes.TrimSpace(raw), &d); err != nil {
		return Settings{}, fmt.Errorf("settings: %w", err)
	}
	if d.Version != Version {
		return Settings{}, fmt.Errorf("settings: unsupported schema version %d", d.Version)
	}
	if d.Format < Format {
		return from1x(d.Settings), nil
	}
	return d.Settings, nil
}

// Encode is s as the file keeps it: indented JSON with its format, its schema
// version and a final newline, readable by the owner who copies it off the scope.
// TRLC-LINKS: REQ-DSO-089
func Encode(s Settings) ([]byte, error) {
	s.Version = Version
	b, err := json.MarshalIndent(document{Format: Format, Settings: s}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// reader is a store that says why a value could not be read (a FileKV):
// a missing value is quiet, anything else is logged.
type reader interface {
	Read(key string) ([]byte, error)
}

// namer is a store that names where a key lives (a FileKV: its path), for
// the log.
type namer interface {
	Name(key string) string
}

// nameOf is where key lives in kv, for the log.
// TRLC-LINKS: REQ-DSO-089
func nameOf(kv hal.KV, key string) string {
	if n, ok := kv.(namer); ok {
		return n.Name(key)
	}
	return key
}

// Load reads the setup under key. ok=false means no restore (missing,
// unreadable, corrupt, another version): the scope starts with its
// defaults. Never fatal, never a panic.
// TRLC-LINKS: REQ-DSO-089
func Load(kv hal.KV, key string, logf func(string, ...any)) (Settings, bool) {
	s, err := load(kv, key, logf)
	return s, err == nil
}

// load is Load with why there is no setup.
// TRLC-LINKS: REQ-DSO-089
func load(kv hal.KV, key string, logf func(string, ...any)) (Settings, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if kv == nil {
		return Settings{}, fs.ErrNotExist
	}
	raw, ok := read(kv, key, logf)
	if !ok {
		return Settings{}, fs.ErrNotExist
	}
	s, err := Parse(raw)
	if err != nil {
		logf("settings: %s: %v — using defaults", nameOf(kv, key), err)
		if !errors.Is(err, ErrNewer) { // that one is not written over
			keepBad(kv, key, raw, logf)
		}
	}
	return s, err
}

// BadSuffix ends the key a stored value that could not be read is kept under.
const BadSuffix = ".bad"

// keepBad keeps raw, key's value that could not be parsed (damaged, or of no
// version known), under key with BadSuffix: the next save writes over key. One
// that is there from before is replaced.
// TRLC-LINKS: REQ-DSO-089
func keepBad(kv hal.KV, key string, raw []byte, logf func(string, ...any)) {
	if len(raw) == 0 || len(raw) > MaxFileSize {
		return // nothing to keep, or not ours
	}
	bad := key + BadSuffix
	if old, ok := kv.Get(bad); ok && bytes.Equal(old, raw) {
		return
	}
	if err := kv.Put(bad, raw); err != nil {
		logf("settings: keep %s: %v", nameOf(kv, bad), err)
		return
	}
	logf("settings: kept as %s", nameOf(kv, bad))
}

// read is key's value in kv; a reason it could not be read other than its
// absence is logged.
// TRLC-LINKS: REQ-DSO-089
func read(kv hal.KV, key string, logf func(string, ...any)) ([]byte, bool) {
	r, ok := kv.(reader)
	if !ok {
		return kv.Get(key)
	}
	b, err := r.Read(key)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		logf("settings: read %s: %v — using defaults", nameOf(kv, key), err)
	}
	return b, err == nil
}

// Save stores s under key. A store that already holds these bytes is left
// as it is: a write and its sync cost milliseconds and wear the medium. A
// newer version's setup is not written over (ErrNewer).
// TRLC-LINKS: REQ-DSO-089
func Save(kv hal.KV, key string, s Settings) error {
	if kv == nil {
		return errors.New("settings: no store")
	}
	b, err := Encode(s)
	if err != nil {
		return err
	}
	if old, ok := kv.Get(key); ok {
		if bytes.Equal(old, b) {
			return nil
		}
		if newer(old, Version) {
			return ErrNewer
		}
	}
	return kv.Put(key, b)
}

// LoadFile is Load of the file at path.
// TRLC-LINKS: REQ-DSO-089
func LoadFile(path string, logf func(string, ...any)) (Settings, bool) {
	return Load(FileKV{Dir: filepath.Dir(path)}, filepath.Base(path), logf)
}

// SaveFile is Save to the file at path.
// TRLC-LINKS: REQ-DSO-089
func SaveFile(path string, s Settings) error {
	return Save(FileKV{Dir: filepath.Dir(path)}, filepath.Base(path), s)
}

// FileKV is a store of one file a key in Dir, written atomically: a
// temporary file beside it, fsync, rename. A power cut mid-save leaves the
// old file or the new one, never a torn one. It has no budget.
type FileKV struct{ Dir string }

var _ hal.KV = FileKV{}

// Name is the key's file.
// TRLC-LINKS: REQ-DSO-089
func (kv FileKV) Name(key string) string { return filepath.Join(kv.Dir, key) }

// Read is the key's file, no more of it than shows it to be too large, with why
// it could not be read.
// TRLC-LINKS: REQ-DSO-089
func (kv FileKV) Read(key string) ([]byte, error) {
	if key != filepath.Base(key) {
		return nil, fs.ErrNotExist
	}
	f, err := os.Open(kv.Name(key))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()                    // only read
	return io.ReadAll(io.LimitReader(f, MaxFileSize+1)) // one too large, or whose size is damaged, shows as such
}

// Get is the key's file.
// TRLC-LINKS: REQ-DSO-089
func (kv FileKV) Get(key string) ([]byte, bool) {
	b, err := kv.Read(key)
	return b, err == nil
}

// putting is held through a Put: two savers of one key would write one
// temporary file, and the file renamed could hold parts of both.
var putting sync.Mutex

// Put writes the key's file atomically. ANY.
// TRLC-LINKS: REQ-DSO-089
func (kv FileKV) Put(key string, val []byte) error {
	if key == "" || key != filepath.Base(key) {
		return hal.Refuse("settings file "+key, "a key is a plain file name")
	}
	putting.Lock()
	defer putting.Unlock()
	path := kv.Name(key)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644) //nolint:gosec // G302: the setup file is the owner's to copy off the scope
	if err != nil {
		return err
	}
	// On a failure the temporary file is cleaned up as far as it can be;
	// the error returned is the one that stopped the save.
	if _, err := f.Write(val); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := Replace(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// syncFile is (*os.File).Sync behind a var, so a test can see what is synced.
var syncFile = (*os.File).Sync

// Replace renames tmp, written and synced, over path and has the new entry on
// the medium when it returns: the file in place is synced, as VFAT writes an
// entry's start cluster with the file, and then its directory. Best effort:
// the file is in place either way.
// TRLC-LINKS: REQ-DSO-089
func Replace(tmp, path string) error {
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	for _, p := range []string{path, filepath.Dir(path)} {
		if f, err := os.Open(p); err == nil { //nolint:gosec // G304: the file just written, and its directory
			_ = syncFile(f)
			_ = f.Close()
		}
	}
	return nil
}

// Budget is 0: unbounded.
// TRLC-LINKS: REQ-DSO-089
func (FileKV) Budget() int { return 0 }
