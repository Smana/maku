// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
	"time"
)

func TestSkillScanConfig(t *testing.T) {
	digest := "ghcr.io/nvidia/skillspector@sha256:" + strings.Repeat("a", 64)
	on := "skillScan:\n  enabled: true\n  image: " + digest + "\n"
	for name, tc := range map[string]struct {
		block   string
		wantErr string
	}{
		"off by default":      {block: ""},
		"on with a digest":    {block: on},
		"networkpolicy":       {block: on + "  isolation: networkpolicy\n"},
		"cilium explicit":     {block: on + "  isolation: cilium\n"},
		"a tag is refused":    {block: "skillScan:\n  enabled: true\n  image: ghcr.io/nvidia/skillspector:latest\n", wantErr: "skillScan.image"},
		"on with no image":    {block: "skillScan:\n  enabled: true\n", wantErr: "skillScan.image"},
		"concurrency bounded": {block: on + "  maxConcurrent: 9\n", wantErr: "skillScan.maxConcurrent"},
		"timeout bounded":     {block: on + "  timeout: 20m\n", wantErr: "skillScan.timeout"},
		"timeout floor":       {block: on + "  timeout: 5s\n", wantErr: "skillScan.timeout"},
		"input bytes bounded": {block: on + "  maxInputBytes: 9437184\n", wantErr: "skillScan.maxInputBytes"},
		"bad namespace":       {block: on + "  namespace: Bad_NS\n", wantErr: "skillScan.namespace"},
		"bad service account": {block: on + "  serviceAccount: Bad_SA\n", wantErr: "skillScan.serviceAccount"},
		"unknown isolation":   {block: on + "  isolation: none\n", wantErr: "skillScan.isolation"},
		"no model stage":      {block: on + "  model:\n    enabled: true\n", wantErr: "model"},
		"an unknown key":      {block: on + "  egress: open\n", wantErr: "egress"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(good + tc.block))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one naming %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e := c.SkillScan.Effective()
			if e.MaxConcurrent != 2 || e.Timeout.Duration != 180*time.Second || e.MaxInputBytes != 4<<20 ||
				e.ServiceAccount != "maku-skill-scan" {
				t.Fatalf("defaults = %+v", e)
			}
			want := "cilium"
			if strings.Contains(tc.block, "networkpolicy") {
				want = "networkpolicy"
			}
			if e.Isolation != want {
				t.Fatalf("isolation = %q, want %q", e.Isolation, want)
			}
		})
	}
}
