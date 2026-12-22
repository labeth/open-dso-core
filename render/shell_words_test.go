// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/design"
)

// Where the layout's room allows it words stand ownSpace apart in every
// typeface, and no text takes more than its room for it.
// TRLC-LINKS: REQ-DSO-324
func TestWordsStandApart(t *testing.T) {
	skin.Lock()
	defer skin.Unlock()
	was := skin.face
	defer setTypeface(was)
	for n := 1; n < len(design.Typefaces); n++ {
		setTypeface(n)
		for _, f := range []Face{fSans, fSansB, fAxis} {
			for _, s := range []string{"previous frame", "No bus decoded", "Searching for a stable edge", "Bus stream is unavailable"} {
				room := UIWidth(s, f)
				ft := fitOwn(s, f, room)
				if ft.w > room+ownSlack && ft.space <= 0 {
					t.Errorf("%s, face %d: %q is %d wide in %d", design.Typefaces[n].Name, f, s, ft.w, room)
				}
				spaces, natural := 0, 0
				for _, r := range s {
					natural += int(own.Faces[f].Glyph(r).Adv)
					if r == ' ' {
						spaces++
					}
				}
				adv := int(own.Faces[f].Glyph(' ').Adv)
				if gap := adv - ft.space; gap < ownSpace && room-natural >= spaces*(ownSpace-adv) {
					t.Errorf("%s, face %d: %q: the words are %d apart with room for more", design.Typefaces[n].Name, f, s, gap)
				}
			}
		}
	}
}
