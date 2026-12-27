// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"os"
	"path/filepath"
	"testing"
)

// A damaged setup, or one of no version known, is kept beside the one the next save
// writes; a good or missing one leaves nothing beside it.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-138
func TestADamagedFileIsKept(t *testing.T) {
	for _, raw := range []string{`{"version":1,"chan`, `{"version":-7}`} {
		dir := t.TempDir()
		kv := FileKV{Dir: dir}
		for _, key := range []string{FileKey, RefsKey} {
			if err := os.WriteFile(filepath.Join(dir, key), []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok := Load(kv, FileKey, t.Logf); ok {
			t.Fatal("a damaged setup was read")
		}
		if _, ok := LoadRefs(kv, t.Logf); ok {
			t.Fatal("damaged references were read")
		}
		if err := Save(kv, FileKey, Settings{}); err != nil {
			t.Fatal(err)
		}
		if _, ok := Load(kv, FileKey, t.Logf); !ok {
			t.Error("the setup saved after is not read")
		}
		for _, key := range []string{FileKey, RefsKey} {
			if b, _ := kv.Get(key + BadSuffix); string(b) != raw {
				t.Errorf("%s kept as %q, want %q", key, b, raw)
			}
		}
	}
	kv := &refsKV{}
	Load(kv, FileKey, t.Logf)
	LoadRefs(kv, t.Logf)
	if kv.writes != 0 {
		t.Errorf("%d writes for a scope's first start", kv.writes)
	}
}
