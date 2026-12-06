// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// The fixtures are SkillSpector 2.13.9's real --recursive output (plan 4 preflight, R2); each
// derived one names its derivation in an unknown "_note" field, which Decode ignores.
func TestDecode(t *testing.T) {
	for name, tc := range map[string]struct {
		file     string
		want     Outcome
		findings int
		complete bool
		wantErr  bool
	}{
		"clean":                            {file: "clean.json", want: OutcomeClean, complete: true},
		"a recursive high finding holds":   {file: "high.json", want: OutcomeHigh, findings: 3, complete: true},
		"an offline partial analysis":      {file: "partial.json", want: OutcomeHigh, findings: 2},
		"a failed run":                     {file: "failed.json", wantErr: true},
		"a single-skill report is refused": {file: "single.json", wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile("testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			r, err := Decode(b)
			if tc.wantErr {
				if !errors.Is(err, ErrFailed) {
					t.Fatalf("err = %v, want ErrFailed", err)
				}
				return
			}
			if err != nil || r.Outcome() != tc.want || len(r.Findings) != tc.findings || r.Complete != tc.complete {
				t.Fatalf("Decode = %+v, %v; want %q, %d findings, complete %v", r, err, tc.want, tc.findings, tc.complete)
			}
			if r.Version != "2.13.9" || r.LLM {
				t.Fatalf("Version %q LLM %v", r.Version, r.LLM)
			}
		})
	}
}

func TestDecodeReadsTheRecursiveIssues(t *testing.T) {
	b, err := os.ReadFile("testdata/high.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	first := r.Findings[0]
	if first != (Finding{Severity: "HIGH", Category: "Supply Chain", File: "curl-skill/scripts/install.sh", Line: 2, Title: "External Script Fetching"}) {
		t.Fatalf("first finding = %+v", first)
	}
	if last := r.Findings[len(r.Findings)-1]; last.Severity != "MEDIUM" || last.File != "curl-skill/SKILL.md" {
		t.Fatalf("findings not ordered worst first: %+v", r.Findings)
	}
	b, err = os.ReadFile("testdata/partial.json")
	if err != nil {
		t.Fatal(err)
	}
	if r, err = Decode(b); err != nil || !strings.HasPrefix(r.Incomplete, "partial: ") {
		t.Fatalf("Incomplete = %q, %v", r.Incomplete, err)
	}
}

// skill wraps one skills[] entry in a recursive report.
func skill(entry string) string {
	return `{"multi_skill": true, "execution_successful": true, "risk_severity": "LOW", "skills_scanned": 1, "skills_omitted": 0,
	"analysis_completeness": {"is_complete": true, "status": "complete"}, "skills": [` + entry + `]}`
}

const okSkill = `{"path": "a", "execution_successful": true, "risk_severity": "LOW",
	"risk_assessment": {"max_issue_severity": "NONE"}, "analysis_completeness": {"is_complete": true, "status": "complete"},
	"metadata": {"skillspector_version": "2.13.9", "llm_requested": false}, "issues": []}`

func TestDecodeRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		in      string
		omitted bool
	}{
		"not JSON":                    {in: "skillspector: error"},
		"truncated":                   {in: skill(okSkill)[:80]},
		"over the byte cap":           {in: `{"x":"` + strings.Repeat("a", MaxReport) + `"}`},
		"no execution field":          {in: `{"multi_skill": true, "skills": [` + okSkill + `]}`},
		"the single-skill shape":      {in: `{"execution_successful": true, "issues": [], "risk_assessment": {"max_issue_severity": "NONE"}}`},
		"no skill scanned":            {in: strings.Replace(skill(""), `"skills_scanned": 1`, `"skills_scanned": 0`, 1)},
		"scanned and listed differ":   {in: strings.Replace(skill(okSkill), `"skills_scanned": 1`, `"skills_scanned": 2`, 1)},
		"a skill output omitted":      {in: strings.Replace(skill(okSkill), `"skills_omitted": 0`, `"skills_omitted": 0, "skills_output_omitted": 1`, 1)},
		"a skill omitted":             {in: strings.Replace(skill(okSkill), `"skills_omitted": 0`, `"skills_omitted": 1`, 1), omitted: true},
		"a skill failed":              {in: skill(strings.Replace(okSkill, `"execution_successful": true`, `"execution_successful": false`, 1))},
		"a skill asked for a model":   {in: skill(strings.Replace(okSkill, `"llm_requested": false`, `"llm_requested": true`, 1))},
		"llm_requested missing":       {in: skill(strings.Replace(okSkill, `, "llm_requested": false`, ``, 1))},
		"an unknown summary severity": {in: skill(strings.Replace(okSkill, `"max_issue_severity": "NONE"`, `"max_issue_severity": "SEVERE"`, 1))},
		"an unknown risk severity":    {in: strings.Replace(skill(okSkill), `"risk_severity": "LOW", "skills_scanned"`, `"risk_severity": "SEVERE", "skills_scanned"`, 1)},
		"an unknown issue severity":   {in: skill(strings.Replace(okSkill, `"issues": []`, `"issues": [{"severity": "SEVERE"}]`, 1))},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Decode([]byte(tc.in))
			if !errors.Is(err, ErrFailed) {
				t.Fatalf("err = %v, want ErrFailed", err)
			}
			if errors.Is(err, ErrSkillsOmitted) != tc.omitted {
				t.Fatalf("err = %v, ErrSkillsOmitted want %v", err, tc.omitted)
			}
		})
	}
}

func TestDecodeTakesTheWorstSeverity(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want Outcome
	}{
		// a summary reading NONE beside a CRITICAL issue must not read clean (review 2, Minor 2)
		"an issue over its summary": {in: skill(strings.Replace(okSkill, `"issues": []`, `"issues": [{"severity": "CRITICAL"}]`, 1)), want: OutcomeHigh},
		"a summary over its issues": {in: skill(strings.Replace(okSkill, `"max_issue_severity": "NONE"`, `"max_issue_severity": "MEDIUM"`, 1)), want: OutcomeFindings},
		"a HIGH score band holds":   {in: skill(strings.Replace(okSkill, `"risk_severity": "LOW"`, `"risk_severity": "HIGH"`, 1)), want: OutcomeHigh},
		"a LOW score band is clean": {in: skill(okSkill), want: OutcomeClean},
		"the worst of two skills": {in: strings.Replace(skill(okSkill+`,`+strings.Replace(okSkill, `"issues": []`, `"issues": [{"severity": "HIGH"}]`, 1)),
			`"skills_scanned": 1`, `"skills_scanned": 2`, 1), want: OutcomeHigh},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := Decode([]byte(tc.in))
			if err != nil || r.Outcome() != tc.want {
				t.Fatalf("Outcome = %q, %v; want %q", r.Outcome(), err, tc.want)
			}
		})
	}
}

func TestDecodeBoundsTheFindings(t *testing.T) {
	issues := strings.TrimSuffix(strings.Repeat(`{"severity": "LOW"},`, MaxFindings+5), ",")
	r, err := Decode([]byte(skill(strings.Replace(okSkill, `"issues": []`, `"issues": [`+issues+`, {"severity": "HIGH"}]`, 1))))
	if err != nil || len(r.Findings) != MaxFindings || r.More != 6 || r.Findings[0].Severity != "HIGH" {
		t.Fatalf("Findings %d More %d first %+v, %v", len(r.Findings), r.More, r.Findings, err)
	}
}

func TestOutcome(t *testing.T) {
	for name, tc := range map[string]struct {
		max  string
		want Outcome
	}{
		"none": {"NONE", OutcomeClean}, "low": {"LOW", OutcomeFindings}, "medium": {"MEDIUM", OutcomeFindings},
		"high": {"HIGH", OutcomeHigh}, "critical": {"CRITICAL", OutcomeHigh},
		"empty fails closed": {"", OutcomeFailed}, "unknown fails closed": {"SEVERE", OutcomeFailed},
	} {
		t.Run(name, func(t *testing.T) {
			if got := (Report{Max: tc.max}).Outcome(); got != tc.want {
				t.Fatalf("Outcome = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		o           Outcome
		code, login string
		state       string
	}{
		"clean succeeds":       {o: OutcomeClean, state: "success"},
		"low succeeds":         {o: OutcomeFindings, state: "success"},
		"high fails":           {o: OutcomeHigh, state: "failure"},
		"a failed scan fails":  {o: OutcomeFailed, code: "timeout", state: "failure"},
		"an override succeeds": {o: OutcomeOverridden, login: "smana", state: "success"},
		"a long login is cut":  {o: OutcomeOverridden, login: strings.Repeat("é", 200), state: "success"},
	} {
		t.Run(name, func(t *testing.T) {
			state, desc := Status(tc.o, tc.code, tc.login)
			if state != tc.state || len([]rune(desc)) > 140 || desc == "" {
				t.Fatalf("Status = %q %q", state, desc)
			}
		})
	}
}

func TestParseOverride(t *testing.T) {
	for name, tc := range map[string]struct {
		body, prefix, reason string
		ok                   bool
	}{
		"with a reason":               {body: "/factory skill-override 1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d the curl is the installer", prefix: "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d", reason: "the curl is the installer", ok: true},
		"full head without reason":    {body: "/factory skill-override 1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"},
		"full head whitespace reason": {body: "/factory skill-override 1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d   \t  "},
		"seven hex is too short (I1)": {body: "/factory skill-override 1a2b3c4"},
		"twelve hex is too short":     {body: "/factory skill-override 1a2b3c4d5e6f"},
		"thirty-nine hex":             {body: "/factory skill-override 1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0"},
		"upper case":                  {body: "/factory skill-override 1A2B3C4D5E6F7A8B9C0D1A2B3C4D5E6F7A8B9C0D"},
		"over forty hex":              {body: "/factory skill-override 1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d1"},
		"no head":                     {body: "/factory skill-override"},
		"not hex":                     {body: "/factory skill-override zzzzzzzzzzzz"},
		"glued to the command":        {body: "/factory skill-override1a2b3c4d5e6f"},
		"not first line":              {body: "lgtm\n/factory skill-override 1a2b3c4d5e6f"},
		"another command":             {body: "/factory remember 1a2b3c4d5e6f"},
	} {
		t.Run(name, func(t *testing.T) {
			p, r, ok := ParseOverride(tc.body)
			if ok != tc.ok || p != tc.prefix || r != tc.reason {
				t.Fatalf("ParseOverride = %q %q %v", p, r, ok)
			}
		})
	}
}

// Skills are the directories the report covers, as the wrapper's copy names them.
func TestDecodeListsTheSkillsScanned(t *testing.T) {
	rep, err := Decode(fixture(t, "high.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"clean-skill", "curl-skill"}; !slices.Equal(rep.Skills, want) {
		t.Fatalf("skills %v, want %v", rep.Skills, want)
	}
	for name, tc := range map[string]struct {
		skills []string
		files  []string
		want   bool
	}{
		"every directory scanned":  {[]string{"a", "b"}, []string{"a/SKILL.md", "b/x/y"}, true},
		"a directory left out":     {[]string{"a"}, []string{"a/SKILL.md", "b/SKILL.md"}, false},
		"a path the wrapper wrote": {[]string{"/tmp/in/a", "./b/"}, []string{"a/SKILL.md", "b/SKILL.md"}, true},
		"a prefix is not the name": {[]string{"ab"}, []string{"a/SKILL.md"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string][]byte{}
			for _, f := range tc.files {
				files[f] = nil
			}
			var r Report
			for _, s := range tc.skills {
				r.Skills = append(r.Skills, skillPath(s))
			}
			if got := r.Covers(files); got != tc.want {
				t.Fatalf("Covers = %v, want %v", got, tc.want)
			}
		})
	}
}
