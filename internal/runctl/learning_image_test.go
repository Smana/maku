// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"errors"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/learning/adapt"
)

func TestPodPinsEvaluatedLearningImageDigest(t *testing.T) {
	digest := "ghcr.io/smana/maku-harness-candidates@sha256:" + strings.Repeat("a", 64)
	r := &v1alpha1.AgentRun{
		ObjectMeta: metav1.ObjectMeta{
			Name: "run-abcd1234", Namespace: "agents",
			Annotations: map[string]string{
				runs.AnnLearningImageDigest: digest,
				runs.AnnLearningVariantSHA:  "sha256:" + strings.Repeat("b", 64),
			},
		},
		Spec: v1alpha1.AgentRunSpec{
			Role: "implementer", Repository: "Smana/maku", Principal: "system:factory", DataClass: "public",
			Image: digest,
			Task:  v1alpha1.AgentRunTask{Text: "Run fix"},
			Learning: &v1alpha1.AgentRunLearning{
				VariantSHA: "sha256:" + strings.Repeat("b", 64),
				Arm:        "canary",
			},
		},
	}
	if err := adapt.VerifyPinnedRunImage(r.Spec.Image, r.Annotations[runs.AnnLearningImageDigest], true); err != nil {
		t.Fatalf("VerifyPinnedRunImage: %v", err)
	}
	pod := Pod(r, Config{Images: Images{Harness: "ghcr.io/smana/maku-harness@sha256:" + strings.Repeat("0", 64)}}, Model{Name: "m", BaseURL: "https://gw.test"}, "abcd1234")
	var gotImage string
	for _, c := range pod.Spec.Containers {
		if c.Name == "harness" {
			gotImage = c.Image
		}
	}
	if gotImage != digest {
		t.Fatalf("harness container image = %q, want exact pinned %q", gotImage, digest)
	}

	// Substituted digest fails closed.
	other := "ghcr.io/smana/maku-harness-candidates@sha256:" + strings.Repeat("f", 64)
	if err := adapt.VerifyPinnedRunImage(other, r.Annotations[runs.AnnLearningImageDigest], true); !errors.Is(err, adapt.ErrImageDigestMismatch) {
		t.Fatalf("substituted digest: got %v, want ErrImageDigestMismatch", err)
	}
}
