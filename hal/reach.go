package hal

import (
	"maps"
	"slices"
)

// ReachableTrigCaps is what board b's trigger runs on any of its images:
// the current image's capabilities with the nodes, protocols and sources of
// every image the board provides. Trigger.Caps is the current image only,
// but a trigger only another image serves is still the user's to choose:
// the owner loads that image (ImageChooser) before it programs the trigger.
// Where both list a node, the current image's limits stand. ANY.
// TRLC-LINKS: REQ-DSO-011
func ReachableTrigCaps(b Board) TrigCaps {
	c := b.Trigger().Caps()
	im, ok := b.Images()
	if !ok {
		return c
	}
	for _, set := range im.Provides() {
		c = c.Union(set.Triggers)
	}
	return c
}

// Union is c with what o adds: o's nodes that c lacks, its protocols and
// sources, the larger stage count and the longer holdoff. c's own nodes keep their limits.
// c is not changed.
// TRLC-LINKS: REQ-DSO-011
func (c TrigCaps) Union(o TrigCaps) TrigCaps {
	out := c
	out.Nodes = make(map[TrigNode]NodeCaps, len(c.Nodes)+len(o.Nodes))
	maps.Copy(out.Nodes, c.Nodes)
	if len(c.Nodes) == 0 && len(o.Nodes) != 0 {
		out.Nodes[NodeEdge] = NodeCaps{} // no nodes listed is the edge trigger (TrigType.Avail)
	}
	for n, nc := range o.Nodes {
		if _, have := out.Nodes[n]; !have {
			out.Nodes[n] = nc
		}
	}
	out.MaxStages = max(c.MaxStages, o.MaxStages)
	out.Reset = c.Reset || o.Reset
	out.MaxHoldoffS = max(c.MaxHoldoffS, o.MaxHoldoffS)
	out.Protocols = slices.Clone(c.Protocols)
	for _, p := range o.Protocols {
		if !slices.Contains(out.Protocols, p) {
			out.Protocols = append(out.Protocols, p)
		}
	}
	out.Sources = slices.Clone(c.Sources)
	for _, s := range o.Sources {
		if !slices.Contains(out.Sources, s) {
			out.Sources = append(out.Sources, s)
		}
	}
	return out
}
