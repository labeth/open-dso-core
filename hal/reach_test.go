package hal_test

import (
	"context"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// edgeImageBoard is the fake on an edge-only image with a second image,
// not loaded, whose qualifiers run pulse and video triggers.
type edgeImageBoard struct{ *halfake.Board }

type edgeTrigger struct{ hal.Trigger }

func (edgeTrigger) Caps() hal.TrigCaps {
	return hal.TrigCaps{Nodes: map[hal.TrigNode]hal.NodeCaps{hal.NodeEdge: {MaxCount: 4}}, MaxStages: 1, Sources: []hal.SourceKind{hal.Analog}}
}

type twoImages struct{}

func (twoImages) Provides() []hal.ImageSet {
	return []hal.ImageSet{
		{Name: "general", Features: []string{"general"}, Triggers: edgeTrigger{}.Caps()},
		{Name: "qualify", Features: []string{"qualify"}, Triggers: hal.TrigCaps{
			Nodes:     map[hal.TrigNode]hal.NodeCaps{hal.NodeEdge: {}, hal.NodePulse: {MinS: 4e-9}, hal.NodeVideo: {}},
			MaxStages: 2, Protocols: []string{"uart"}, Sources: []hal.SourceKind{hal.Analog},
		}},
	}
}
func (twoImages) Current() hal.ImageSet                { return twoImages{}.Provides()[0] }
func (twoImages) Load(context.Context, []string) error { return nil }
func (b edgeImageBoard) Trigger() hal.Trigger          { return edgeTrigger{b.Board.Trigger()} }
func (edgeImageBoard) Images() (hal.Images, bool)      { return twoImages{}, true }

// A trigger type only an image not loaded runs is reachable: the model
// takes it (the owner loads that image), and a type no image runs is still
// refused. The current image's limits stand where both list a node.
// TRLC-LINKS: REQ-DSO-011
func TestReachableTrigCaps(t *testing.T) {
	b := edgeImageBoard{halfake.New(halfake.Config{})}
	if b.Trigger().Caps().Has(hal.NodePulse) {
		t.Fatal("the fixture's current image has a pulse node")
	}
	rc := hal.ReachableTrigCaps(b)
	for _, n := range []hal.TrigNode{hal.NodeEdge, hal.NodePulse, hal.NodeVideo} {
		if !rc.Has(n) {
			t.Errorf("reachable caps lack %v", n)
		}
	}
	if rc.Has(hal.NodeSlope) {
		t.Error("reachable caps list a slope node no image has")
	}
	if got := rc.Nodes[hal.NodeEdge].MaxCount; got != 4 {
		t.Errorf("edge MaxCount = %d, want the current image's 4", got)
	}
	if rc.MaxStages != 2 || len(rc.Protocols) != 1 || len(rc.Sources) != 1 {
		t.Errorf("stages/protocols/sources = %d %v %v, want 2 [uart] [analog]", rc.MaxStages, rc.Protocols, rc.Sources)
	}

	m := instrument.New(instrument.State{Channels: make([]hal.Channel, 2)}, nil)
	m.SetTrigCaps(func() hal.TrigCaps { return hal.ReachableTrigCaps(b) })
	if err := m.SetTrigTypeOf(instrument.TrigPulse); err != nil {
		t.Errorf("pulse on the qualifier image: %v", err)
	}
	if err := m.SetTrigTypeOf(instrument.TrigSlope); err == nil {
		t.Error("slope, which no image runs, was taken")
	}
}

// No nodes listed is the edge trigger: a union with another image keeps it.
// TRLC-LINKS: REQ-DSO-011
func TestTrigCapsUnionKeepsImplicitEdge(t *testing.T) {
	u := hal.TrigCaps{}.Union(hal.TrigCaps{Nodes: map[hal.TrigNode]hal.NodeCaps{hal.NodePulse: {}}})
	if !u.Has(hal.NodeEdge) || !u.Has(hal.NodePulse) {
		t.Errorf("union = %v, want edge and pulse", u.Nodes)
	}
}
