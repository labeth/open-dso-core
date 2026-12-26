// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A saved setup is on the stick when the save returns: the file in place is
// synced after its rename, then the directory.
// TRLC-LINKS: REQ-DSO-089
func TestASavedFileIsSyncedInPlace(t *testing.T) {
	kv := FileKV{Dir: t.TempDir()}
	var synced []string
	old := syncFile
	defer func() { syncFile = old }()
	syncFile = func(f *os.File) error {
		synced = append(synced, filepath.Base(f.Name()))
		return old(f)
	}
	if err := kv.Put("a.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.json", filepath.Base(kv.Dir)}; !slices.Equal(synced, want) {
		t.Errorf("synced after the rename: %q, want %q", synced, want)
	}
}
