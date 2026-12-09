// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestChecksResultValidate(t *testing.T) {
	sha := strings.Repeat("a", 40)
	tree := strings.Repeat("b", 40)
	decl := strings.Repeat("c", 40)
	good := ChecksResult{
		Head:        sha,
		Tree:        tree,
		Declaration: decl,
		Round:       1,
		Seconds:     12.5,
		Steps: []ChecksStep{
			{Name: "kustomize-build", CI: "validate / kustomize", Result: "pass", Seconds: 10.2},
			{Name: "docs-links", CI: "docs / links", Result: "skip", Seconds: 0, Reason: "not selected"},
			{Name: "vmrule-tests", CI: "validate / vmrules", Result: "fail", Seconds: 2.3, Tail: []string{"boom"}},
		},
	}
	for name, mut := range map[string]struct {
		fn      func(*ChecksResult)
		wantErr bool
	}{
		"valid run":                      {func(*ChecksResult) {}, false},
		"valid round 2":                  {func(r *ChecksResult) { r.Round = 2 }, false},
		"valid skipped run":              {func(r *ChecksResult) { *r = ChecksResult{Head: sha, Round: 1, Skipped: "deadline"} }, false},
		"bad head sha":                   {func(r *ChecksResult) { r.Head = "abc" }, true},
		"bad tree sha on non-skipped":    {func(r *ChecksResult) { r.Tree = "abc" }, true},
		"bad declaration on non-skipped": {func(r *ChecksResult) { r.Declaration = "" }, true},
		"round 0 rejected":               {func(r *ChecksResult) { r.Round = 0 }, true},
		"round 3 rejected":               {func(r *ChecksResult) { r.Round = 3 }, true},
		"negative seconds rejected":      {func(r *ChecksResult) { r.Seconds = -1 }, true},
		"NaN seconds rejected":           {func(r *ChecksResult) { r.Seconds = math.NaN() }, true},
		"unknown skipped reason":         {func(r *ChecksResult) { *r = ChecksResult{Head: sha, Round: 1, Skipped: "other"} }, true},
		"skipped with steps rejected":    {func(r *ChecksResult) { r.Skipped = "deadline" }, true},
		"too many steps":                 {func(r *ChecksResult) { r.Steps = make([]ChecksStep, 33) }, true},
		"invalid step result":            {func(r *ChecksResult) { r.Steps[0].Result = "error" }, true},
		"invalid step name":              {func(r *ChecksResult) { r.Steps[0].Name = "BAD_NAME" }, true},
		"duplicate step name":            {func(r *ChecksResult) { r.Steps[1].Name = r.Steps[0].Name }, true},
		"tail on pass rejected":          {func(r *ChecksResult) { r.Steps[0].Tail = []string{"x"} }, true},
		"tail on skip rejected":          {func(r *ChecksResult) { r.Steps[1].Tail = []string{"x"} }, true},
		"tail over 60 lines rejected":    {func(r *ChecksResult) { r.Steps[2].Tail = make([]string, 61) }, true},
		"tail over 8000 chars rejected":  {func(r *ChecksResult) { r.Steps[2].Tail = []string{strings.Repeat("x", 8001)} }, true},
		"reason over 200 chars rejected": {func(r *ChecksResult) { r.Steps[1].Reason = strings.Repeat("r", 201) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := good
			r.Steps = append([]ChecksStep(nil), good.Steps...)
			mut.fn(&r)
			err := r.Validate()
			if (err != nil) != mut.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, mut.wantErr)
			}
		})
	}
	b, err := json.Marshal(MessagePayload{Kind: KindChecksResult, Text: "ok", Delivery: DeliveryNone, ChecksResult: &good})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got MessagePayload
	if err := json.Unmarshal(b, &got); err != nil || got.ChecksResult == nil || got.ChecksResult.Head != sha {
		t.Fatalf("roundtrip: %v %+v", err, got)
	}
}
