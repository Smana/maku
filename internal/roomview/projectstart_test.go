// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/projectwire"
)

// The lines under the title and under "Needs you", for each way a project can stand.
func TestProjectDetailSaysWhatAPersonDecides(t *testing.T) {
	const page = "its page (" + rooms + "/projects/k3f7a2qz)"
	paused := &projectwire.Act{By: "sam", At: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	start := func(mine int, others ...projectwire.StartOthers) *projectwire.Start {
		s := &projectwire.Start{AmountMicroUSD: int64(mine) * 5_100_000, Others: others}
		for i := range mine {
			s.Issues = append(s.Issues, projectwire.StartIssue{Repository: "acme/platform", Issue: i + 1})
		}
		return s
	}
	infra, web := projectwire.StartOthers{Repository: "acme/infra", Issues: 2}, projectwire.StartOthers{Repository: "acme/web", Issues: 1}
	usedUp := &projectwire.Amount{ApprovedMicroUSD: 35_700_000, SpentMicroUSD: 34_500_000, LeftMicroUSD: 1_200_000, MoreMicroUSD: 15_300_000}
	for name, tc := range map[string]struct {
		set  func(v *projectwire.View)
		head string // the end of the first line
		want string // what follows the second one, after an empty line
	}{
		"before a Start, for who may start all of it": {func(v *projectwire.View) { v.Start = start(7) }, "$8.42", "Start 7 issues, up to $35.70, on " + page + "."},
		"for who may start some of it":                {func(v *projectwire.View) { v.Start = start(1, infra, web) }, "$8.42", "Start 1 issue, up to $5.10, on " + page + ".\n3 more wait for someone who may start tasks in acme/infra and acme/web."},
		"for who may start none of it":                {func(v *projectwire.View) { v.Start = start(0, infra) }, "$8.42", "2 issues wait for someone who may start tasks in acme/infra."},
		"one issue, for who may start none of it":     {func(v *projectwire.View) { v.Start = start(0, web) }, "$8.42", "1 issue waits for someone who may start tasks in acme/web."},
		"paused, for who may resume it":               {func(v *projectwire.View) { v.Paused, v.MayControl = paused, true }, "$8.42", "Paused by @sam: nothing new starts until you resume it on " + page + "."},
		"paused, for anyone else":                     {func(v *projectwire.View) { v.Paused = paused }, "$8.42", "Paused by @sam: nothing new starts until someone who may start tasks in acme/platform resumes it."},
		"paused before anything else started": {func(v *projectwire.View) { v.Paused, v.MayControl, v.Start = paused, true, start(2) }, "$8.42",
			"Paused by @sam: nothing new starts until you resume it on " + page + ".\nOnce it is resumed, you can start 2 issues, up to $10.20."},
		"the amount used up, for who may add to it": {func(v *projectwire.View) { v.Amount, v.Pending, v.MayControl, v.NeedsYou = usedUp, 3, true, 1 }, "1 needs you · $34.50 of $35.70",
			"Needs you\n- The amount is used up · $1.20 of $35.70 left · 3 issues wait for more · add $15.30 or stop here on " + page},
		"the amount used up, for anyone else": {func(v *projectwire.View) { v.Amount, v.Pending = usedUp, 3 }, "$34.50 of $35.70",
			"The amount is used up: $1.20 of $35.70 left. It takes someone who may start tasks in acme/platform to add to it."},
		"closed": {func(v *projectwire.View) { v.State, v.Paused, v.Amount = "closed", paused, usedUp }, "$34.50 of $35.70", ""},
	} {
		t.Run(name, func(t *testing.T) {
			cost := int64(8_420_000)
			v := projectwire.View{ID: "k3f7a2qz", Title: "SSO", Repository: "acme/platform", Issue: 412, State: "open", CostMicroUSD: &cost}
			tc.set(&v)
			first, rest, _ := strings.Cut(projectDetail1(t, v, textOpts(now)), "\n")
			_, rest, _ = strings.Cut(rest, "\n")
			if !strings.HasSuffix(first, " · "+tc.head) || strings.Trim(rest, "\n") != tc.want {
				t.Errorf("got  %q\n%s\nwant %q\n%s", first, rest, tc.head, tc.want)
			}
		})
	}
}

// Under "Not started" an issue has its status only when the heading does not say it.
func TestProjectDetailListsWhatIsNotStarted(t *testing.T) {
	out := projectDetail1(t, projectDetailView(), textOpts(now))
	want := "\nNot started\nStart 1 issue, up to $5.10, on its page (" + rooms + "/projects/k3f7a2qz).\n1 more waits for someone who may start tasks in octo/lib.\n" +
		"- platform#416 A page for the docs\n- octo/lib#4 Another flag · by @alice · Stopped — cancelled · d2k9x4mf (" + rooms + "/r/d2k9x4mf)\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("want at the end\n%s\ngot\n%s", want, out)
	}
}
