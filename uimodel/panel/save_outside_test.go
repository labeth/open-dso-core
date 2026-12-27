// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// tdivStore keeps the time/div a setup is saved at.
type tdivStore struct {
	memSlots
	c    *Controller
	tdiv float64
}

// TRLC-LINKS: REQ-DSO-136
func (m *tdivStore) SetupWriter(int) func() error {
	at := m.c.snap().st.TdivSet()
	return func() error { m.tdiv = at; return nil }
}

// TRLC-LINKS: REQ-DSO-136
func (m *tdivStore) SetupFileWriter(string) func() error { return m.SetupWriter(0) }

// TRLC-LINKS: REQ-DSO-136
func (m *tdivStore) SaveSetup(n int) error { return m.SetupWriter(n)() }

// TRLC-LINKS: REQ-DSO-136
func (m *tdivStore) SaveSetupFile(string) error { return m.SetupWriter(0)() }

// TRLC-LINKS: REQ-DSO-136
func (m *tdivStore) RecallSetupFile(string) error { return nil }

// A setup saved by a page or SCPI while AUTO or a search for a bus has the scope on
// settings of its own keeps the user's.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-137, REQ-DSO-212, REQ-DSO-293
func TestASaveFromOutsideKeepsTheUsersSettings(t *testing.T) {
	for name, save := range map[string]func(*SharedSetups) error{
		"a slot": func(s *SharedSetups) error { return s.SaveSetup(3) },
		"a file": func(s *SharedSetups) error { return s.SaveSetupFile("mine") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, _, before := searchBench(t, wsview.Bus, tone)
				m := &tdivStore{memSlots: memSlots{saved: map[int]bool{}}, c: b.c}
				b.c.SetSetupMemory(m)
				was := b.c.snap().st.TdivSet()
				pressAuto(t, b.c, true)
				if b.c.snap().st.TdivSet() == was {
					t.Fatal("AUTO never stepped the time/div: it proves nothing")
				}
				if err := save(b.c.SharedSetups()); err != nil {
					t.Fatal(err)
				}
				if m.tdiv != was {
					t.Errorf("saved at %g s/div, the user's is %g", m.tdiv, was)
				}
				if d := settingsDiffer(before, allSettings(b.c)); len(d) > 0 {
					t.Errorf("not as before: %v", d)
				}
				<-b.c.End()
			})
		})
	}
}

// A setup saved from outside while one is written is refused, as at the scope.
// TRLC-LINKS: REQ-DSO-136
func TestASaveFromOutsideWaitsItsTurn(t *testing.T) {
	c, _, _ := newC(t)
	c.SetSetupMemory(&memSlots{saved: map[int]bool{}})
	c.setupSaving = 2
	if err := c.SharedSetups().SaveSetup(3); !errors.Is(err, errSetupSaving) {
		t.Errorf("a save beside another: %v", err)
	}
}
