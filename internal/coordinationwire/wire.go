// SPDX-License-Identifier: Apache-2.0

// Package coordinationwire is a coordination parent's filtered view (coordinationview.View) as its JSON
// reads, without the Task CRD's types: the fields its flow, its card lines and a chat channel's
// projection read, decoded from the same bytes the broker serves. It is a leaf free of Kubernetes, so
// roomview and the chat adapter render a family without importing the factory. FlowOf is the one
// derivation of flow.coordination; coordinationview delegates to it.
package coordinationwire

import (
	"encoding/json"
	"slices"

	"github.com/Smana/maku/internal/summary"
)

// View is the filtered view's read model. Its JSON names are coordination.CoordinationView's and
// coordinationview.View's; a field the readers here never read is left out and ignored on decode.
type View struct {
	ParentTask          string          `json:"parentTask"`
	Phase               string          `json:"phase"`
	Reason              string          `json:"reason"`
	Plan                Plan            `json:"plan"`
	PlanHash            string          `json:"planHash"`
	ParentConfirmation  *Confirmation   `json:"parentConfirmation,omitempty"`
	ChildAuthorizations []Authorization `json:"childAuthorizations"`
	Children            []Child         `json:"children"`
	Artifacts           []Artifact      `json:"artifacts"`
	IntegrationAttempts []Attempt       `json:"integrationAttempts"`
	Budget              Budget          `json:"budget"`
	Recovery            *Recovery       `json:"recovery,omitempty"`
	RestrictedChildren  int             `json:"restrictedChildren"`
}

// Plan is the CoordinationPlan's read model: its id, title, version, primary, children and integration.
type Plan struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Version     int32       `json:"version"`
	Primary     Primary     `json:"primary"`
	Children    []PlanChild `json:"children"`
	Integration Integration `json:"integration"`
}

// Primary is the plan's primary repository.
type Primary struct {
	Repository string `json:"repository"`
}

// PlanChild is one planned child: its id, repository, roles and what it waits on.
type PlanChild struct {
	ID         string     `json:"id"`
	Repository string     `json:"repository"`
	Roles      []string   `json:"roles"`
	DependsOn  []string   `json:"dependsOn,omitempty"`
	Consumes   []Consumer `json:"consumes,omitempty"`
}

// Consumer is an artifact a child consumes from another.
type Consumer struct {
	From     string `json:"from"`
	Artifact string `json:"artifact"`
	Required bool   `json:"required"`
}

// Integration is the family's integration plan; a nil BeforeDependents is true (MR9).
type Integration struct {
	Role             string `json:"role"`
	BeforeDependents *bool  `json:"beforeDependents,omitempty"`
}

// EffectiveBeforeDependents is whether a dependent merge waits for a passing integration.
func (i Integration) EffectiveBeforeDependents() bool {
	return i.BeforeDependents == nil || *i.BeforeDependents
}

// Confirmation is the parent's confirmation, at the plan hash it confirmed.
type Confirmation struct {
	PlanHash string `json:"planHash"`
}

// Authorization is one child's authorization, at a plan version and a child fingerprint.
type Authorization struct {
	ChildID          string `json:"childID"`
	ChildFingerprint string `json:"childFingerprint"`
	PlanVersion      int32  `json:"planVersion"`
}

// Child is one filed child as the view shows it.
type Child struct {
	ID                 string   `json:"id"`
	Repository         string   `json:"repository"`
	Task               string   `json:"task"`
	Room               string   `json:"room"`
	IssueURL           string   `json:"issueURL"`
	PRURL              string   `json:"prURL,omitempty"`
	Phase              string   `json:"phase"`
	Reason             string   `json:"reason"`
	Fingerprint        string   `json:"fingerprint"`
	HeadSHA            string   `json:"headSHA,omitempty"`
	IntegrationRelease *Release `json:"integrationRelease,omitempty"`
}

// Release is the head a passing integration released.
type Release struct {
	HeadSHA string `json:"headSHA"`
}

// Artifact is a landed artifact.
type Artifact struct {
	ChildID string `json:"childID"`
	Name    string `json:"name"`
}

// Attempt is one integration attempt.
type Attempt struct {
	Purpose string `json:"purpose"`
	State   string `json:"state"`
	Reason  string `json:"reason"`
}

// Budget is the family's visible spend and ceiling.
type Budget struct {
	TotalMicroUSD              int64 `json:"totalMicroUSD"`
	PlanningSettledMicroUSD    int64 `json:"planningSettledMicroUSD"`
	ChildrenSettledMicroUSD    int64 `json:"childrenSettledMicroUSD"`
	IntegrationSettledMicroUSD int64 `json:"integrationSettledMicroUSD"`
}

// Recovery is the parent's one proposed recovery.
type Recovery struct {
	Code    string `json:"code"`
	ChildID string `json:"childID,omitempty"`
}

// Of decodes a summary's coordination JSON; false when there is none or it does not decode.
func Of(raw json.RawMessage) (View, bool) {
	var v View
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return View{}, false
	}
	return v, true
}

// reasonArtifactPending is a dependent's reason while a required artifact has not landed.
const reasonArtifactPending = "artifact_pending"

// FlowOf is v's flow.coordination.
func FlowOf(v View) *summary.CoordinationFlow {
	f := &summary.CoordinationFlow{PlanVersion: v.Plan.Version, PlanHash: v.PlanHash, Nodes: []summary.CoordinationNode{}, Edges: []summary.CoordinationEdge{}, RestrictedChildren: v.RestrictedChildren}
	parentOK := v.ParentConfirmation != nil && v.ParentConfirmation.PlanHash == v.PlanHash
	allOK := parentOK
	dependents := false
	for _, c := range v.Plan.Children {
		live := liveChild(v, c.ID)
		n := summary.CoordinationNode{ID: c.ID, Kind: summary.NodeChild, ChildID: c.ID, Repository: c.Repository, Roles: slices.Clone(c.Roles)}
		switch {
		case !parentOK:
			n.RequiredConfirmation = summary.ConfirmParent
		case !authorized(v, c.ID, live):
			n.RequiredConfirmation = summary.ConfirmChild
		}
		if n.RequiredConfirmation != "" {
			allOK = false
		}
		pending := false
		for _, in := range c.Consumes {
			state := "pending"
			if landed(v, in.From, in.Artifact) {
				state = "landed"
			} else if in.Required {
				pending = true
			}
			f.Edges = append(f.Edges, summary.CoordinationEdge{From: in.From, To: c.ID, Kind: summary.EdgeArtifact, Name: in.From + "/" + in.Artifact, State: state})
		}
		if len(c.DependsOn) > 0 {
			dependents = true
		}
		if live != nil {
			n.Phase, n.Reason, n.Room, n.IssueURL, n.PRURL = live.Phase, live.Reason, live.Room, live.IssueURL, live.PRURL
		}
		if pending && n.Reason == "" {
			n.Reason = reasonArtifactPending
		}
		n.Disabled = n.RequiredConfirmation != "" || pending || live == nil || live.Task == ""
		f.Nodes = append(f.Nodes, n)
	}
	// An integration reads every child at once: with one withheld, it would show the viewer a
	// state and subjects resting on what they may not read.
	if v.RestrictedChildren > 0 || len(v.Plan.Children) == 0 {
		return f
	}
	roles := []string{v.Plan.Integration.Role}
	if dependents && v.Plan.Integration.EffectiveBeforeDependents() {
		f.Nodes = append(f.Nodes, integrationNode(v, summary.IntegrationBeforeNode, "beforeDependentMerge", roles, allOK))
		for _, c := range v.Plan.Children {
			if len(c.DependsOn) == 0 {
				f.Edges = append(f.Edges, summary.CoordinationEdge{From: c.ID, To: summary.IntegrationBeforeNode, Kind: summary.EdgeIntegration, State: attemptState(v, "beforeDependentMerge")})
				continue
			}
			f.Edges = append(f.Edges, summary.CoordinationEdge{From: summary.IntegrationBeforeNode, To: c.ID, Kind: summary.EdgeIntegration, State: releaseState(liveChild(v, c.ID))})
		}
	}
	f.Nodes = append(f.Nodes, integrationNode(v, summary.IntegrationFinalNode, "final", roles, allOK))
	for _, c := range v.Plan.Children {
		f.Edges = append(f.Edges, summary.CoordinationEdge{From: c.ID, To: summary.IntegrationFinalNode, Kind: summary.EdgeIntegration, State: attemptState(v, "final")})
	}
	return f
}

func liveChild(v View, id string) *Child {
	for i := range v.Children {
		if v.Children[i].ID == id {
			return &v.Children[i]
		}
	}
	return nil
}

// authorized is whether id holds an authorization at this plan version and, once the child has a
// fingerprint, for that fingerprint.
func authorized(v View, id string, live *Child) bool {
	return slices.ContainsFunc(v.ChildAuthorizations, func(a Authorization) bool {
		return a.ChildID == id && a.PlanVersion == v.Plan.Version && (live == nil || live.Fingerprint == "" || a.ChildFingerprint == live.Fingerprint)
	})
}

func landed(v View, from, name string) bool {
	return slices.ContainsFunc(v.Artifacts, func(a Artifact) bool { return a.ChildID == from && a.Name == name })
}

// latestAttempt is the newest attempt for purpose: the core appends them oldest first.
func latestAttempt(v View, purpose string) *Attempt {
	for i := len(v.IntegrationAttempts) - 1; i >= 0; i-- {
		if v.IntegrationAttempts[i].Purpose == purpose {
			return &v.IntegrationAttempts[i]
		}
	}
	return nil
}

func attemptState(v View, purpose string) string {
	if a := latestAttempt(v, purpose); a != nil && a.State != "" {
		return a.State
	}
	return "pending"
}

// releaseState is whether a passing integration released this dependent's exact current head.
func releaseState(live *Child) string {
	switch {
	case live == nil || live.IntegrationRelease == nil:
		return "pending"
	case live.HeadSHA != "" && live.IntegrationRelease.HeadSHA == live.HeadSHA:
		return "released"
	default:
		return "stale"
	}
}

func integrationNode(v View, id, purpose string, roles []string, confirmed bool) summary.CoordinationNode {
	n := summary.CoordinationNode{ID: id, Kind: summary.NodeIntegration, Roles: roles, Disabled: !confirmed}
	if a := latestAttempt(v, purpose); a != nil {
		n.Phase, n.Reason = a.State, a.Reason
		n.Disabled = false
	}
	return n
}
