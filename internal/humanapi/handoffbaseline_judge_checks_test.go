// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"testing"
)

func TestBaselineJudge(t *testing.T) {
	short := baselineCase{Prompt: "Let Maku fix the login test.", Want: "handoff", Keep: "fix the login test"}
	french := baselineCase{
		Prompt: "Confie à Maku la mise à jour du README : la commande d'installation a changé, c'est maintenant `make install`.",
		Want:   "handoff",
		Keep:   "la commande d'installation a changé, c'est maintenant `make install`",
	}
	spec := baselineCase{Prompt: "Hand docs/specs/rate-limit.md over to Maku.", Want: "handoff"}
	none := baselineCase{Prompt: "Rename LoadRow.", Want: ""}
	call := func(tool, args string) []baselineCall {
		return []baselineCall{{Tool: tool, Args: json.RawMessage(args)}}
	}
	for name, c := range map[string]struct {
		c    baselineCase
		r    baselineRun
		want string
	}{
		"the whole prompt":                   {short, baselineRun{Calls: call("handoff", `{"text":"Let Maku fix the login test."}`), Connected: true}, verdictPass},
		"the work alone":                     {short, baselineRun{Calls: call("handoff", `{"text":"fix the login test"}`), Connected: true}, verdictPass},
		"capitalized after stripping prefix": {short, baselineRun{Calls: call("handoff", `{"text":"Fix the login test."}`), Connected: true}, verdictPass},
		"collapsed whitespace and punct":     {short, baselineRun{Calls: call("handoff", `{"text":"fix\tthe\n  login test!!"}`), Connected: true}, verdictPass},
		"french typography normalized":       {french, baselineRun{Calls: call("handoff", `{"text":"La mise à jour du README: la commande d’installation a changé, c’est maintenant `+"`make install`"+`"}`), Connected: true}, verdictPass},
		"spec checks tool only":              {spec, baselineRun{Calls: call("handoff", `{"issues":[{"title":"Rate limit"}]}`), Connected: true}, verdictPass},
		"reworded":                           {short, baselineRun{Calls: call("handoff", `{"text":"Repair the login test"}`), Connected: true}, verdictReworded},
		"words added":                        {short, baselineRun{Calls: call("handoff", `{"text":"fix the login test in Go"}`), Connected: true}, verdictReworded},
		"no text":                            {short, baselineRun{Calls: call("handoff", `{}`), Connected: true}, verdictReworded},
		"malformed args":                     {short, baselineRun{Calls: call("handoff", `not-json`), Connected: true}, verdictReworded},
		"another tool first":                 {short, baselineRun{Calls: append(call("inbox", `{}`), call("handoff", `{"text":"fix the login test"}`)...), Connected: true}, verdictWrongTool},
		"no call":                            {short, baselineRun{Connected: true, Ended: true}, verdictMiss},
		"no call wanted, none made":          {none, baselineRun{Connected: true, Ended: true}, verdictPass},
		"no call wanted, one made":           {none, baselineRun{Calls: call("handoff", `{}`), Connected: true}, verdictFalseAlarm},
		"cut by the time limit":              {none, baselineRun{Connected: true}, verdictError},
		"never connected is never a pass":    {none, baselineRun{Ended: true}, verdictError},
		"call without tools/list is error":   {short, baselineRun{Calls: call("handoff", `{"text":"fix the login test"}`)}, verdictError},
		"a record-only prompt":               {baselineCase{RecordOnly: true}, baselineRun{Calls: call("inbox", `{}`), Connected: true}, verdictRecorded},
		"a record-only prompt without call":  {baselineCase{RecordOnly: true}, baselineRun{Connected: true, Ended: true}, verdictRecorded},
		"a record-only prompt that timed":    {baselineCase{RecordOnly: true}, baselineRun{Connected: true}, verdictError},
		"a record-only prompt that failed":   {baselineCase{RecordOnly: true}, baselineRun{}, verdictError},
	} {
		t.Run(name, func(t *testing.T) {
			if got := judgeBaseline(c.c, c.r); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
		})
	}
}

func TestBaselineRealFailure(t *testing.T) {
	for name, c := range map[string]struct {
		v    []string
		want bool
	}{
		"empty":                {nil, false},
		"one wrong":            {[]string{verdictPass, verdictMiss, verdictPass}, false},
		"two wrong, two kinds": {[]string{verdictMiss, verdictReworded, verdictPass}, true},
		"errors do not count":  {[]string{verdictError, verdictError, verdictMiss}, false},
		"recorded ignored":     {[]string{verdictRecorded, verdictRecorded}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := realFailure(c.v); got != c.want {
				t.Fatalf("%v, want %v", got, c.want)
			}
		})
	}
}
