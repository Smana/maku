// SPDX-License-Identifier: Apache-2.0

// Package harness is the one list of the coding agents a run may use: the name a claim, a label and
// a config carry, the image it runs, the model providers it can call and whether it is open source.
// Go asks this package; what cannot import it (CRD markers, Python, chart values, workflows,
// dashboards) keeps a literal copy that copies_test.go compares with it. It links no Kubernetes.
package harness

import (
	"slices"
	"strings"
)

// The names spec.harness, harness:<name> labels and AGENT_HARNESS carry.
const (
	OpenHands = "openhands"
	OpenCode  = "opencode"
	Codex     = "codex"
)

// Harness is one coding agent.
type Harness struct {
	Name string
	// Title is the name a person reads.
	Title string
	// ImageKey is its image's key under the maku chart's runController.images, and the
	// run-controller config's images.
	ImageKey string
	// Image is the last element of its image's repository.
	Image string
	// Only are the gateway provider presets it can call; empty means any.
	Only []string
	// Never are the presets it cannot call, whatever Only says.
	Never []string
	// Limit is why Only or Never is set, for the task's comment.
	Limit string
	// OpenSource is whether its licence is an open source one. Only an open source harness may have
	// an image Maku publishes.
	OpenSource bool
	// Ephemeral is a harness whose conversation lives in its process: a run on it is never suspended,
	// since its new pod would start the task again.
	Ephemeral bool
	// Unreleased is a harness being built: its image and driver exist, and no claim, label or config
	// may name it yet.
	Unreleased bool
}

// All returns every harness, the fallback first, those being built included.
func All() []Harness {
	return []Harness{
		{Name: OpenHands, Title: "OpenHands", ImageKey: "harness", Image: "maku-harness", OpenSource: true},
		// Vertex refuses OpenCode's tool schemas through the gateway: a 400 on exclusiveMinimum
		// (agentgateway#4242, maku#798).
		{Name: OpenCode, Title: "OpenCode", ImageKey: "opencode", Image: "maku-opencode", OpenSource: true,
			Never: []string{"vertex"}, Limit: "#798"},
		// Codex speaks the Responses API only, which the gateway serves for the openai preset alone.
		{Name: Codex, Title: "Codex", ImageKey: "codex", Image: "maku-codex", OpenSource: true, Ephemeral: true,
			Only: []string{"openai"}, Limit: "it needs an alias the gateway serves from the openai preset"},
	}
}

// Released returns the harnesses a run may name, in All's order.
func Released() []Harness {
	return slices.DeleteFunc(All(), func(h Harness) bool { return h.Unreleased })
}

// Names returns every released harness's name, in All's order.
func Names() []string {
	all := Released()
	names := make([]string, len(all))
	for i, h := range all {
		names[i] = h.Name
	}
	return names
}

// ByName returns the released harness called name.
func ByName(name string) (Harness, bool) {
	all := Released()
	if i := slices.IndexFunc(all, func(h Harness) bool { return h.Name == name }); i >= 0 {
		return all[i], true
	}
	return Harness{}, false
}

// Valid reports whether name is a harness.
func Valid(name string) bool {
	_, ok := ByName(name)
	return ok
}

// OneOf spells the names for an error message: "openhands, opencode or codex".
func OneOf() string {
	names := Names()
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// CanCall reports whether h can call a model served by provider, a gateway provider preset. An
// unknown provider ("") is refused only by a harness that names the ones it can call.
func (h Harness) CanCall(provider string) bool {
	if slices.Contains(h.Never, provider) {
		return false
	}
	return len(h.Only) == 0 || slices.Contains(h.Only, provider)
}
