// SPDX-License-Identifier: Apache-2.0

package coordinationview

import (
	"encoding/json"

	"github.com/Smana/maku/internal/coordinationwire"
	"github.com/Smana/maku/internal/factory/coordination"
	"github.com/Smana/maku/internal/summary"
)

// Attach puts v on s, as JSON, and its flow on s.Flow, creating an empty run flow when s has none.
// The run flow's own fields are left as they were.
func Attach(s *summary.Summary, v View) {
	raw, _ := json.Marshal(v) // strings, numbers and times only: it cannot fail
	s.Coordination = raw
	if s.Flow == nil {
		s.Flow = &summary.Flow{Nodes: []summary.FlowNode{}}
	}
	s.Flow.Coordination = FlowOf(v)
}

// Of is the view a summary carries, when it carries one.
func Of(s summary.Summary) (View, bool) {
	var v View
	if len(s.Coordination) == 0 || json.Unmarshal(s.Coordination, &v) != nil {
		return View{}, false
	}
	return v, true
}

// FlowOf is v's flow.coordination: coordinationwire's one derivation, over v's own JSON.
func FlowOf(v View) *summary.CoordinationFlow { return coordinationwire.FlowOf(Wire(v)) }

// Wire is v as coordinationwire reads it: the same JSON, decoded into the Kubernetes-free read model.
func Wire(v View) coordinationwire.View {
	raw, _ := json.Marshal(v) // strings, numbers and times only: it cannot fail
	w, _ := coordinationwire.Of(raw)
	return w
}

// OverviewOf is v's room-list row.
func OverviewOf(v View) summary.CoordinationOverview {
	o := summary.CoordinationOverview{PlanVersion: v.Plan.Version, RestrictedChildren: v.RestrictedChildren, Children: []summary.CoordinationChildState{}}
	if v.Recovery != nil {
		o.RecoveryCode = v.Recovery.Code
	}
	for _, c := range v.Plan.Children {
		s := summary.CoordinationChildState{ID: c.ID, DependsOn: append([]string{}, c.DependsOn...)}
		if live := liveChild(v, c.ID); live != nil {
			s.Phase, s.Reason, s.IssueURL, s.PRURL = live.Phase, live.Reason, live.IssueURL, live.PRURL
		}
		o.Children = append(o.Children, s)
	}
	return o
}

func liveChild(v View, id string) *coordination.CoordinationChildView {
	for i := range v.Children {
		if v.Children[i].ID == id {
			return &v.Children[i]
		}
	}
	return nil
}

// NeedsOf is what needs/v1 reads of v (summary.CoordinationNeeds).
func NeedsOf(v View) *summary.CoordinationNeeds {
	n := &summary.CoordinationNeeds{ParentTask: v.ParentTask, PlanVersion: v.Plan.Version, Primary: v.Plan.Primary.Repository, Flow: FlowOf(v)}
	if v.Recovery != nil {
		n.RecoveryCode = v.Recovery.Code
	}
	return n
}
