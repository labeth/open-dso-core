// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"errors"
	"strings"
	"testing"
)

// Files of versions to come: a format or a schema version this one does not
// know, and a field that has become something else.
var filesToCome = []string{
	`{"format":3,"version":1,"tdiv_s":0.001}`,
	`{"format":2,"version":2,"tdiv_s":0.001}`,
	`{"format":3,"version":1,"tdiv_s":{"main":0.001},"slots":"elsewhere"}`,
}

// A newer version's setup memories are refused in words, by number and by
// name, and are neither changed nor copied; so is a save over one.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-089
func TestANewerVersionsSetupIsRefused(t *testing.T) {
	for _, raw := range filesToCome {
		kv := &refsKV{m: map[string][]byte{SlotFile(1): []byte(raw), "bench.json": []byte(raw)}}
		s := Slots{KV: kv, Key: SlotFile, Collect: func() Settings { return Settings{} }, Apply: func(Settings) { t.Error("applied") }}
		for what, err := range map[string]error{
			"recall": s.RecallSetup(1), "recall by name": s.RecallSetupFile("bench.json"),
			"save": s.SaveSetup(1), "save by name": s.SaveSetupFile("bench.json"),
		} {
			if !errors.Is(err, ErrNewer) || !strings.Contains(err.Error(), "newer version") {
				t.Errorf("%s: %v", what, err)
			}
		}
		if _, ok := s.PeekSetup(1); ok {
			t.Error("shown as a setup")
		}
		if kv.writes != 0 || string(kv.m[SlotFile(1)]) != raw || string(kv.m["bench.json"]) != raw {
			t.Errorf("%d writes, now %q", kv.writes, kv.m)
		}
	}
}

// Beside a newer version's settings and references this version keeps its own,
// and finds them again.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-138
func TestOwnFilesBesideANewerVersions(t *testing.T) {
	for _, raw := range filesToCome {
		kv := &refsKV{m: map[string][]byte{FileKey: []byte(raw), RefsKey: []byte(raw)}}
		key, isNewer := OwnKey(kv, FileKey)
		if !isNewer || key == FileKey {
			t.Fatalf("the settings go to %s", key)
		}
		if _, ok := Load(kv, FileKey, t.Logf); ok {
			t.Error("newer settings were read")
		}
		if err := Save(kv, key, Settings{TdivS: 1e-3}); err != nil {
			t.Fatal(err)
		}
		if s, ok := Load(kv, key, t.Logf); !ok || s.TdivS != 1e-3 {
			t.Errorf("this version's settings: %v, %g", ok, s.TdivS)
		}
		if _, ok := LoadRefs(kv, t.Logf); ok {
			t.Error("newer references were read")
		}
		var r Refs
		r.Slots[1].Has = true
		if err := SaveRefs(kv, r); err != nil {
			t.Fatal(err)
		}
		if got, ok := LoadRefs(kv, t.Logf); !ok || !got.Slots[1].Has {
			t.Errorf("this version's references: %v, %+v", ok, got)
		}
		if string(kv.m[FileKey]) != raw || string(kv.m[RefsKey]) != raw || len(kv.m) != 4 {
			t.Errorf("the newer files were touched: %q", kv.m)
		}
	}
	if key, isNewer := OwnKey(&refsKV{}, FileKey); isNewer || key != FileKey {
		t.Errorf("a scope without a file keeps it at %s", key)
	}
}
