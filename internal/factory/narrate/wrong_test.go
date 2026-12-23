// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"regexp"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// CS6: the monitor verdict on the pull request names the label; the control issue's copy does not.
func TestTheVerdictSaysHowToCallAMergeWrong(t *testing.T) {
	const how = "Found it wrong later? Label this pull request `factory/wrong`."
	tk := &v1alpha1.Task{}
	if b := MonitorVerdict(tk, 12, "healthy", nil, false, false).Body; !strings.Contains(b, how) {
		t.Errorf("on the pull request: %q", b)
	}
	if b := MonitorVerdict(tk, 12, "healthy", nil, true, false).Body; strings.Contains(b, how) {
		t.Errorf("on the control issue: %q", b)
	}
}

// CS6: a wrong call's sentence dates the report and names the policy.
func TestWrongCall(t *testing.T) {
	merged := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		labels []string
		days   int
		want   string
		not    string
	}{
		"twelve days on":   {[]string{"factory/auto-merged:docs"}, 12, "Wrong call on `docs`: #398, reported by a maintainer 12 days after the merge.", "Reason:"},
		"one day on":       {[]string{"factory/merged:docs"}, 1, "reported by a maintainer 1 day after the merge.\n\nIf the policy would have merged it, the count toward promotion restarts, and the call counts toward its pause.", "blocks"},
		"the same day":     {[]string{"factory/merged:docs"}, 0, "reported by a maintainer the day it merged.", "Reason:"},
		"no policy judged": {nil, 0, "Wrong call: #398, reported", "restarts"},
		"an audit":         {[]string{"factory/audit:docs", "factory/wrong"}, 3, "Maku asked a maintainer about it, and they changed it", "days after"},
	} {
		t.Run(name, func(t *testing.T) {
			ev := WrongCall(tc.labels, 398, merged, merged.AddDate(0, 0, tc.days), true)
			if ev.Key != "wrong-398" || !strings.Contains(ev.Body, tc.want) || strings.Contains(ev.Body, tc.not) {
				t.Fatalf("%+v", ev)
			}
		})
	}
}

// CS6: the maintainer's reason mentions nobody, links nowhere and is cut.
func TestWrongReason(t *testing.T) {
	for name, tc := range map[string]struct{ reason, want, not string }{
		"made inert": {"@everyone see\nhttps://x.test and #1", "Reason: ＠everyone see https:⁄⁄x.test and ＃1", "@everyone"},
		"cut":        {strings.Repeat("é", 400), strings.Repeat("é", MaxWrongReason) + "…", strings.Repeat("é", MaxWrongReason+1)},
	} {
		ev := WrongReason(398, tc.reason)
		if !regexp.MustCompile(`^wrong-reason-398-[0-9a-f]{12}$`).MatchString(ev.Key) || !strings.Contains(ev.Body, tc.want) || strings.Contains(ev.Body, tc.not) {
			t.Errorf("%s: %+v", name, ev)
		}
	}
}
