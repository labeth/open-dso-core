// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/labeth/open-dso-core/hal"
)

// ErrNewer refuses a stored value of a newer version of the firmware: what its
// fields mean is not known here. It is neither read nor written over.
var ErrNewer = errors.New("saved by a newer version of this firmware")

// newer reports whether raw says it is of a newer format or schema version than
// this firmware's; both stores count their versions up from the same 1.
// TRLC-LINKS: REQ-DSO-089
func newer(raw []byte, version int) bool {
	var n struct {
		Version int `json:"version"`
		Format  int `json:"format"`
	}
	return len(raw) <= MaxFileSize && json.Unmarshal(raw, &n) == nil && (n.Version > version || n.Format > Format)
}

// OwnKey is the key this version keeps the value of key under: key itself, or,
// where a newer version's value is, one beside it. The newer value is there
// unchanged when the user goes back to that version.
// TRLC-LINKS: REQ-DSO-089, REQ-DSO-138
func OwnKey(kv hal.KV, key string) (own string, isNewer bool) {
	raw, ok := kv.Get(key)
	if !ok || !newer(raw, Version) {
		return key, false
	}
	return fmt.Sprintf("%s.format%d.json", strings.TrimSuffix(key, ".json"), Format), true
}
