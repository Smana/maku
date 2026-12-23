// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/runwatch"
)

const valid = `
publicURL: https://rooms.priv.aws.ogenki.io
runIssuers:
  - issuer: https://oidc.eks.eu-west-3.amazonaws.com/id/X
    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys
    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'
systemIssuer:
  issuer: https://oidc.eks.eu-west-3.amazonaws.com/id/X
  jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys
systemPrincipals:
  system:serviceaccount:agent-system:agent-factory: system:factory
human:
  issuer: https://auth.example.test
  jwksURL: https://auth.example.test/oauth/v2/keys
  clientIDFile: /etc/room-broker/oidc/client-id
  projectIDFile: /etc/room-broker/oidc/project-id
  origin: https://rooms.example.test
  groups:
    admin: agents-admin
    member: agents-member
`

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.RunIssuers) != 1 || c.SystemPrincipals["system:serviceaccount:agent-system:agent-factory"] != "system:factory" {
		t.Fatalf("%+v", c)
	}
	if c.TLS.CertFile != DefaultCertFile || c.TLS.KeyFile != DefaultKeyFile {
		t.Fatalf("the :8443 pair defaults to the GP-18 mount, got %+v", c.TLS)
	}
	if c.Human.ProjectIDFile != "/etc/room-broker/oidc/project-id" ||
		c.Human.Groups != (GroupsConfig{Admin: "agents-admin", Member: "agents-member"}) {
		t.Fatalf("human: %+v", c.Human)
	}
}

// Merge policy stage 5: human.approvalMemory is off unless a file turns it on.
func TestLoadApprovalMemory(t *testing.T) {
	if c, err := Load(write(t, valid)); err != nil || c.Human.ApprovalMemory {
		t.Fatalf("%v %v", c.Human.ApprovalMemory, err)
	}
	if c, err := Load(write(t, valid+"  approvalMemory: true\n")); err != nil || !c.Human.ApprovalMemory {
		t.Fatalf("%v %v", c.Human.ApprovalMemory, err)
	}
}

// access is the human.access block and the GitHub account link it reads from, appended to valid.
const access = githubLink + "  access:\n    ttl: 5m\n"

// accessWithTTL is access with its TTL set to ttl.
func accessWithTTL(ttl string) string { return githubLink + "  access:\n    ttl: " + ttl + "\n" }

// D7: human.access turns the GitHub check on. Absent, it stays nil, and rooms are admins-only.
func TestLoadAccess(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil || c.Human.Access != nil {
		t.Fatalf("no access block: %+v, %v", c.Human.Access, err)
	}
	c, err = Load(write(t, valid+githubLink+"  access: {}\n"))
	if err != nil || c.Human.Access == nil || c.Human.Access.TTL.Duration != 5*time.Minute {
		t.Fatalf("the TTL defaults to 5m: %+v, %v", c.Human.Access, err)
	}
	c, err = Load(write(t, valid+accessWithTTL("90s")))
	if err != nil || c.Human.Access.TTL.Duration != 90*time.Second {
		t.Fatalf("%+v, %v", c.Human.Access, err)
	}
}

// v2 suspend: off unless the file turns it on, and its idle threshold stays under the attended
// approval's 30 minutes, so a run is suspended before its approval expires.
func TestLoadSuspend(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil || c.Suspend.Enabled || c.Suspend.After.Duration != 5*time.Minute {
		t.Fatalf("off, after 5m by default: %+v, %v", c.Suspend, err)
	}
	c, err = Load(write(t, valid+"suspend:\n  enabled: true\n  after: 10m\n"))
	if err != nil || !c.Suspend.Enabled || c.Suspend.After.Duration != 10*time.Minute {
		t.Fatalf("%+v, %v", c.Suspend, err)
	}
	for _, after := range []string{"30s", "26m"} {
		if _, err := Load(write(t, valid+"suspend:\n  after: "+after+"\n")); err == nil || !strings.Contains(err.Error(), "suspend.after") {
			t.Errorf("after %s: %v", after, err)
		}
	}
}

// I8: the agents' :8090 listener has a top-level block of its own, so it cannot be confused with
// human.mcp. Absent, it starts as every existing deployment expects, and ROOMS_MCP_KEY alone
// decides who may call it; an explicit false is the opt-out.
func TestRoomToolsDefaultAndStrictDecode(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"the existing bytes, no block: today's :8090 listener", valid, true},
		{"an empty block enables", valid + "roomTools: {}\n", true},
		{"enabled: false is the opt-out", valid + "roomTools:\n  enabled: false\n", false},
		{"enabled: true is explicit", valid + "roomTools:\n  enabled: true\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(write(t, tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.RoomToolsEnabled(); got != tc.want {
				t.Fatalf("roomTools enabled = %v, want %v", got, tc.want)
			}
		})
	}
	// Strict decoding reaches the new block too: a typo, or a "boolean" that is a string, fails the
	// rollout rather than silently starting a listener the operator meant to close.
	for _, tc := range []struct{ name, body string }{
		{"a misspelt key", valid + "roomTools:\n  enable: false\n"},
		{"a string boolean", valid + "roomTools:\n  enabled: \"false\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(write(t, tc.body)); err == nil {
				t.Fatal("want a decode error")
			}
		})
	}
}

// CD28: human.needs.enabled turns the human needs door on, and it ships on — the list is read-only, so
// the spec turns it on with the release. An absent block is on, and an explicit false is the opt-out the
// decoder keeps rather than overrides.
func TestNeedsSwitch(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"the existing bytes, no block: on", valid, true},
		{"an empty block is on", valid + "  needs: {}\n", true},
		{"enabled: true is explicit", valid + "  needs:\n    enabled: true\n", true},
		{"enabled: false is the opt-out", valid + "  needs:\n    enabled: false\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(write(t, tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.Human.NeedsEnabled(); got != tc.want {
				t.Fatalf("human.needs enabled = %v, want %v", got, tc.want)
			}
		})
	}
	// Strict decoding reaches the new block too: a typo, or a "boolean" that is a string, fails the
	// rollout rather than silently serving or closing a door the operator meant otherwise.
	for _, tc := range []struct{ name, body string }{
		{"a misspelt key", valid + "  needs:\n    enable: false\n"},
		{"a string boolean", valid + "  needs:\n    enabled: \"false\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(write(t, tc.body)); err == nil {
				t.Fatal("want a decode error")
			}
		})
	}
}

func TestLoadRefuses(t *testing.T) {
	replace := func(old, repl string) string { return strings.Replace(valid, old, repl, 1) }
	for _, c := range []struct {
		name, body, want string
	}{
		{"a bad subPattern fails the rollout, not the first request",
			"runIssuers: [{issuer: x, jwksURL: y, subPattern: '('}]", "subPattern"},
		{"a subPattern without its one capture group",
			replace("([a-z2-7]{8})", "[a-z2-7]{8}"), "one capture group"},
		{"a subPattern with two capture groups",
			replace("([a-z2-7]{8})", "(([a-z2-7]{8}))"), "one capture group"},
		{"an unknown field is a typo", valid + "systemPrincipal: {}\n", "unknown field"},
		{"no run issuer", "systemIssuer: {issuer: x, jwksURL: https://x/keys}\n", "runIssuers"},
		{"a JWKS URL that is not https", replace("jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n    subPattern",
			"jwksURL: http://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n    subPattern"), "https"},
		{"no system issuer", replace("systemIssuer:\n  issuer: https://oidc.eks.eu-west-3.amazonaws.com/id/X\n", "systemIssuer:\n"), "systemIssuer"},
		{"a system principal that is not system:*", replace(": system:factory", ": human:alice"), "system:"},
		{"not YAML", "runIssuers: [", "config"},
		// Ruling AS-a: ZITADEL mints the ids, so they are files read at use, never literals.
		{"a literal project id", replace("  projectIDFile:", "  projectID: p\n  projectIDFile:"), "unknown field"},
		{"no human issuer", replace("  issuer: https://auth.example.test\n", ""), "human: issuer"},
		{"a human JWKS URL that is not https", replace("jwksURL: https://auth.example.test", "jwksURL: http://auth.example.test"), "human: jwksURL"},
		{"no client id file", replace("  clientIDFile: /etc/room-broker/oidc/client-id\n", ""), "human.clientIDFile"},
		{"no project id file", replace("  projectIDFile: /etc/room-broker/oidc/project-id\n", ""), "human.projectIDFile"},
		{"no origin", replace("  origin: https://rooms.example.test\n", ""), "human.origin"},
		{"an origin with a path", replace("origin: https://rooms.example.test", "origin: https://rooms.example.test/r"), "human.origin"},
		{"no admin group", replace("    admin: agents-admin\n", ""), "human.groups.admin"},
		{"no member group", replace("    member: agents-member\n", ""), "human.groups.member"},
		{"one group for both", replace("member: agents-member", "member: agents-admin"), "human.groups"},
		// D7: a revoked read lags by the cache at most.
		{"an access TTL over 5 minutes", valid + accessWithTTL("6m"), "human.access.ttl"},
		{"a negative access TTL", valid + accessWithTTL("-1m"), "human.access.ttl"},
		{"an access TTL without its unit", valid + accessWithTTL("300"), "duration"},
		{"no GitHub link", valid + "  access:\n    ttl: 5m\n", "human.access: needs human.githubLink"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(write(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
	t.Run("a missing file", func(t *testing.T) {
		if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
			t.Fatal("a missing config must fail startup")
		}
	})
}

func TestLoadRuns(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.Runs != runwatch.DefaultKind {
		t.Fatalf("no runs block: %+v", c.Runs)
	}
	if c.Runs != (runwatch.Kind{Group: "maku.ogenki.io", Namespace: "agents", NamePrefix: "run-"}) {
		t.Fatalf("the default is the run-controller's kind: %+v", c.Runs)
	}
	const other = "runs:\n  group: maku.ogenki.io\n  namePrefix: agent-run-\n"
	// The run- issuer cannot authenticate an agent-run-<id> ServiceAccount: refused at start.
	if _, err := Load(write(t, valid+other)); err == nil || !strings.Contains(err.Error(), "runs") || !strings.Contains(err.Error(), "runIssuers") {
		t.Fatalf("want a runs/runIssuers error, got %v", err)
	}
	c, err = Load(write(t, strings.Replace(valid, "agents:run-", "agents:agent-run-", 1)+other))
	if err != nil {
		t.Fatal(err)
	}
	if c.Runs != (runwatch.Kind{Group: "maku.ogenki.io", Namespace: "agents", NamePrefix: "agent-run-"}) {
		t.Fatalf("runs %+v", c.Runs)
	}
	// cloud-native-ref's Crossplane AgentRun is refused by name (v4 step 8, D5).
	if _, err := Load(write(t, valid+"runs:\n  group: cloud.ogenki.io\n  namePrefix: run-\n")); err == nil || !strings.Contains(err.Error(), "removed in v4 step 8 (D5)") {
		t.Fatalf("want the XR's group refused, got %v", err)
	}
	if _, err := Load(write(t, valid+"runs:\n  namePrefix: run\n")); err == nil || !strings.Contains(err.Error(), "runs:") {
		t.Fatalf("want a runs: error, got %v", err)
	}
}

const systemIssuerBlock = `systemIssuer:
  issuer: https://oidc.eks.eu-west-3.amazonaws.com/id/X
  jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys
`

const systemPrincipalsBlock = `systemPrincipals:
  system:serviceaccount:agent-system:agent-factory: system:factory
`

// Only the factory calls with a system token, and the factory is off in the quickstart: an absent
// systemIssuer is legal, and the broker still answers 401 on the system routes. Principals without
// it authenticate nobody, so they are refused by name.
func TestSystemIssuerOptional(t *testing.T) {
	none := strings.Replace(strings.Replace(valid, systemIssuerBlock, "", 1), systemPrincipalsBlock, "", 1)
	c, err := Load(write(t, none))
	if err != nil {
		t.Fatalf("no systemIssuer and no principals must load: %v", err)
	}
	if c.SystemIssuer != nil || len(c.SystemPrincipals) != 0 {
		t.Fatalf("absent stays absent: issuer %+v, principals %v", c.SystemIssuer, c.SystemPrincipals)
	}
	null := strings.Replace(none, "human:\n", "systemIssuer: null\nhuman:\n", 1)
	if c, err := Load(write(t, null)); err != nil || c.SystemIssuer != nil {
		t.Fatalf("systemIssuer: null must load as absent: %+v, %v", c.SystemIssuer, err)
	}
	empty := strings.Replace(none, "human:\n", "systemIssuer: {}\nhuman:\n", 1)
	if c, err := Load(write(t, empty)); err != nil || c.SystemIssuer != nil {
		t.Fatalf("an all-empty systemIssuer block is the absent one: %+v, %v", c.SystemIssuer, err)
	}
	half := strings.Replace(valid, systemIssuerBlock, "systemIssuer:\n  issuer: https://x\n", 1)
	if _, err := Load(write(t, half)); err == nil {
		t.Fatal("an issuer without jwksURL must be refused")
	}
	principals := strings.Replace(valid, systemIssuerBlock, "", 1)
	_, err = Load(write(t, principals))
	if err == nil || !strings.Contains(err.Error(), "systemPrincipals") || !strings.Contains(err.Error(), "systemIssuer") {
		t.Fatalf("systemPrincipals without systemIssuer must be refused by name, got %v", err)
	}
}

// The existing JWKS bytes keep loading to the same values: the mode is the default spelled out,
// not a new requirement on a deployed broker's config.
func TestExistingJWKSConfigUnchanged(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.RunIssuers) != 1 || len(c.SystemPrincipals) != 1 || c.SystemIssuer == nil {
		t.Fatalf("%+v", c)
	}
	run := c.RunIssuers[0]
	if run.Issuer != "https://oidc.eks.eu-west-3.amazonaws.com/id/X" ||
		run.JWKSURL != "https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys" ||
		run.SubPattern != `^system:serviceaccount:agents:run-([a-z2-7]{8})$` {
		t.Fatalf("runIssuers[0] %+v", run)
	}
	sys := c.SystemIssuer
	if sys.Issuer != "https://oidc.eks.eu-west-3.amazonaws.com/id/X" ||
		sys.JWKSURL != "https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys" || sys.SubPattern != "" {
		t.Fatalf("systemIssuer %+v", sys)
	}
	if got := c.SystemPrincipals["system:serviceaccount:agent-system:agent-factory"]; got != "system:factory" {
		t.Fatalf("systemPrincipals %v", c.SystemPrincipals)
	}
	if c.Human.Issuer != "https://auth.example.test" || c.Human.EffectiveMode() != HumanModeOIDC {
		t.Fatalf("human %+v", c.Human)
	}
}

// A mode names how the issuer is verified: jwks is the default the existing bytes get, tokenreview
// asks the apiserver for the fixed audience and carries no issuer URL. The audience is a constant,
// never a config field. Either mode serves the system issuer too.
func TestIssuerModesAndDefaults(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RunIssuers[0].EffectiveMode(); got != IssuerModeJWKS || c.RunIssuers[0].Mode != IssuerModeJWKS {
		t.Fatalf("a run issuer with no mode is jwks: %q / %q", c.RunIssuers[0].Mode, got)
	}
	if c.SystemIssuer == nil || c.SystemIssuer.Mode != IssuerModeJWKS || c.SystemIssuer.EffectiveMode() != IssuerModeJWKS {
		t.Fatalf("a system issuer with no mode is jwks: %+v", c.SystemIssuer)
	}
	explicit := strings.Replace(valid, "    subPattern:", "    mode: jwks\n    subPattern:", 1)
	if c, err := Load(write(t, explicit)); err != nil || c.RunIssuers[0].Mode != IssuerModeJWKS {
		t.Fatalf("mode: jwks is the default spelled out: %+v, %v", c.RunIssuers, err)
	}
	tr := "runIssuers:\n  - mode: tokenreview\n    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'\n"
	if c, err := Load(write(t, replaceRunIssuers(valid, tr))); err != nil || c.RunIssuers[0].EffectiveMode() != IssuerModeTokenReview {
		t.Fatalf("a tokenreview run issuer must load: %+v, %v", c.RunIssuers, err)
	}
	// The system issuer accepts either mode, and takes only what that mode uses.
	for name, tc := range map[string]struct {
		block string
		want  string // "", or the field the refusal must name
	}{
		"tokenreview":                {"systemIssuer:\n  mode: tokenreview\n", ""},
		"tokenreview with an issuer": {"systemIssuer:\n  mode: tokenreview\n  issuer: https://x\n", "systemIssuer"},
		"tokenreview with a pattern": {"systemIssuer:\n  mode: tokenreview\n  subPattern: '^x-(\\w+)$'\n", "systemIssuer"},
		"unknown mode":               {"systemIssuer:\n  mode: oidc\n", "systemIssuer"},
		"jwks without a jwksURL":     {"systemIssuer:\n  issuer: https://x\n", "systemIssuer"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, strings.Replace(valid, systemIssuerBlock, tc.block, 1)))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("%s must load: %v", tc.block, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: want a %s refusal, got %v", tc.block, tc.want, err)
			}
		})
	}
	// No audience field: TokenReview's audiences are authn.AudienceRun and authn.AudienceSystem.
	audience := strings.Replace(valid, "    subPattern:", "    audience: room-broker\n    subPattern:", 1)
	if _, err := Load(write(t, audience)); err == nil || !strings.Contains(err.Error(), "audience") {
		t.Fatalf("runIssuers[].audience must be refused as unknown, got %v", err)
	}
}

// replaceRunIssuers swaps valid's runIssuers block for repl.
func replaceRunIssuers(body, repl string) string {
	const old = "runIssuers:\n  - issuer: https://oidc.eks.eu-west-3.amazonaws.com/id/X\n    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'\n"
	if !strings.Contains(body, old) {
		panic("fixture's runIssuers block changed")
	}
	return strings.Replace(body, old, repl, 1)
}

func TestRunIssuerTokenReviewMode(t *testing.T) {
	tr := "runIssuers:\n  - mode: tokenreview\n    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'\n"
	if _, err := Load(write(t, replaceRunIssuers(valid, tr))); err != nil {
		t.Fatalf("tokenreview issuer must load: %v", err)
	}
	withURL := "runIssuers:\n  - mode: tokenreview\n    issuer: https://x\n    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'\n"
	if _, err := Load(write(t, replaceRunIssuers(valid, withURL))); err == nil {
		t.Fatal("tokenreview with an issuer URL must be refused")
	}
	bad := "runIssuers:\n  - mode: oidc\n    subPattern: '^x-([a-z2-7]{8})$'\n"
	if _, err := Load(write(t, replaceRunIssuers(valid, bad))); err == nil {
		t.Fatal("an unknown mode must be refused")
	}
}

// localConfig is valid with the human block replaced by mode: local.
var localConfig = func() string {
	head, _, _ := strings.Cut(valid, "human:\n")
	return strings.Replace(head, "https://rooms.priv.aws.ogenki.io", "http://localhost:8080", 1) + "human:\n  mode: local\n"
}()

func TestHumanLocalMode(t *testing.T) {
	c, err := Load(write(t, localConfig))
	if err != nil {
		t.Fatalf("local mode must load: %v", err)
	}
	if c.Human.Groups.Admin == "" || c.Human.Groups.Member == "" || c.Human.Origin != "http://localhost:8080" {
		t.Fatalf("local mode defaults the group names and origin: %+v", c.Human)
	}
	mixed := strings.Replace(localConfig, "mode: local", "mode: local\n  issuer: https://idp", 1)
	if _, err := Load(write(t, mixed)); err == nil {
		t.Fatal("local mode with OIDC fields must be refused")
	}
	if _, err := Load(write(t, strings.Replace(localConfig, "http://localhost:8080", "http://rooms.example.com", 1))); err == nil {
		t.Fatal("local mode with a non-loopback publicURL must be refused")
	}
	for _, extra := range []string{"  origin: https://elsewhere.example\n", "  groups:\n    admin: a\n    member: b\n",
		"  preset: generic\n", "  tokenUse: id\n", "  audience: a\n", "  audienceFile: /a\n", "  rolesClaim: groups\n", "  scopes: [groups]\n"} {
		if _, err := Load(write(t, localConfig+extra)); err == nil {
			t.Fatalf("local mode must refuse %q", extra)
		}
	}
	for _, u := range []string{"http://localhost:8080/", "https://localhost:8080", "http://localhost", "http://user@localhost:8080", "http://localhost:8080/x"} {
		if _, err := Load(write(t, strings.Replace(localConfig, "http://localhost:8080", u, 1))); err == nil {
			t.Fatalf("publicURL %q must be refused in local mode", u)
		}
	}
	if _, err := Load(write(t, strings.Replace(localConfig, "http://localhost:8080", "http://127.0.0.1:9000", 1))); err != nil {
		t.Fatalf("127.0.0.1 with a port: %v", err)
	}
	if _, err := Load(write(t, strings.Replace(valid, "human:\n", "human:\n  mode: bogus\n", 1))); err == nil {
		t.Fatal("an unknown mode must be refused")
	}
}

// human.dashboards is optional in either mode, and local mode checks it as OIDC mode does.
func TestHumanLocalModeDashboards(t *testing.T) {
	c, err := Load(write(t, localConfig+"  dashboards:\n"+dashboard("Room", "'https://grafana.example.com/?r={room}'")))
	if err != nil || len(c.Human.Dashboards) != 1 {
		t.Fatalf("local mode takes dashboards: %+v, %v", c.Human.Dashboards, err)
	}
	if _, err := Load(write(t, localConfig+"  dashboards:\n"+dashboard("Room", "'http://grafana.example.com/'"))); err == nil ||
		!strings.Contains(err.Error(), "human.dashboards[0]") {
		t.Fatalf("local mode must check dashboards: %v", err)
	}
}

// Local mode has one fixed loopback user and no IdP to name a sponsored principal or a repository's
// GitHub identity, so every human.mcp feature is refused by name: the rollout fails rather than
// carrying a switch the broker can never honour.
func TestHumanLocalModeRefusesMCP(t *testing.T) {
	tests := []struct {
		name, mcp, want string
	}{
		{"enabled", "  mcp:\n    enabled: true\n", "human.mcp.enabled: mode local"},
		{"sponsored", "  mcp:\n    sponsored:\n      - name: slack-app\n        clientIDFile: /etc/room-broker/sponsored/slack-app\n",
			"human.mcp.sponsored: mode local"},
		{"start", "  mcp:\n    start:\n      except: [Smana/a]\n", "human.mcp.start: mode local"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(write(t, localConfig+tc.mcp))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	// The switch is off by default, and an empty block changes nothing.
	if _, err := Load(write(t, localConfig+"  mcp: {}\n")); err != nil {
		t.Fatalf("an empty mcp block: %v", err)
	}
	// OIDC mode keeps validating /mcp as before: the refusal is local mode's alone.
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	if _, err := Load(write(t, maku+"  mcp:\n    enabled: true\n")); err != nil {
		t.Fatalf("oidc mode with /mcp on: %v", err)
	}
}

// localBare is local mode and nothing else: no publicURL (the port-forward's origin is the default)
// and no OIDC field.
const localBare = `
runIssuers:
  - issuer: https://oidc.eks.eu-west-3.amazonaws.com/id/X
    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys
    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'
human:
  mode: local
`

// localAt is localBare with publicURL set.
func localAt(u string) string { return "publicURL: " + u + "\n" + localBare }

// The bytes every deployed broker already carries need no edit: an empty mode is OIDC, and the
// defaults those values had before local mode existed are the ones they still get.
func TestExistingConfigDefaultsUnchanged(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.Human.Mode != HumanModeOIDC {
		t.Fatalf("mode %q: an unset mode is oidc", c.Human.Mode)
	}
	if c.Human.EffectiveGroups() != c.Human.Groups ||
		c.Human.EffectiveGroups() != (GroupsConfig{Admin: "agents-admin", Member: "agents-member"}) {
		t.Fatalf("oidc keeps the configured groups: %+v", c.Human.EffectiveGroups())
	}
	if c.PublicURL != "https://rooms.priv.aws.ogenki.io" || c.Human.Origin != "https://rooms.example.test" ||
		c.Human.Issuer != "https://auth.example.test" || c.Human.ClientIDFile != "/etc/room-broker/oidc/client-id" {
		t.Fatalf("config: %+v", c)
	}
	if c.Human.Access != nil || c.Human.MCP.Enabled || len(c.Human.MCP.Sponsored) != 0 || len(c.Human.MCP.SessionStart) != 0 {
		t.Fatalf("human switches: %+v", c.Human)
	}
	if c.TLS != (TLSConfig{CertFile: DefaultCertFile, KeyFile: DefaultKeyFile}) || c.Suspend != (SuspendConfig{After: Duration{DefaultSuspendAfter}}) {
		t.Fatalf("defaults: tls %+v suspend %+v", c.TLS, c.Suspend)
	}
}

// A local install names only the mode: the listener is the loopback port-forward, so publicURL and
// origin default to it, the groups are fixed, and every IdP or /mcp field is refused by name.
func TestLoadLocalHuman(t *testing.T) {
	t.Run("publicURL and origin default to the port-forward", func(t *testing.T) {
		c, err := Load(write(t, localBare))
		if err != nil {
			t.Fatal(err)
		}
		if c.PublicURL != "http://localhost:8080" || c.Human.Origin != c.PublicURL {
			t.Fatalf("publicURL %q origin %q", c.PublicURL, c.Human.Origin)
		}
		if c.Human.EffectiveGroups() != (GroupsConfig{Admin: "admin", Member: "member"}) || c.Human.Groups != c.Human.EffectiveGroups() {
			t.Fatalf("local groups: %+v", c.Human.EffectiveGroups())
		}
	})
	t.Run("publicURL", func(t *testing.T) {
		for _, u := range []string{"http://localhost:18080", "http://127.0.0.1:8080"} {
			if _, err := Load(write(t, localAt(u))); err != nil {
				t.Fatalf("%s must be accepted: %v", u, err)
			}
		}
		for _, u := range []string{"https://rooms.example", "http://0.0.0.0:8080", "http://localhost:8080/r/3kq7x2ma"} {
			if _, err := Load(write(t, localAt(u))); err == nil || !strings.Contains(err.Error(), "publicURL") {
				t.Fatalf("%s must be refused by name, got %v", u, err)
			}
		}
	})
	t.Run("every oidc field is refused by name", func(t *testing.T) {
		for _, tc := range []struct{ name, extra, want string }{
			{"issuer", "  issuer: https://idp.example\n", "human.issuer"},
			{"jwksURL", "  jwksURL: https://idp.example/keys\n", "human.jwksURL"},
			{"clientIDFile", "  clientIDFile: /etc/room-broker/oidc/client-id\n", "human.clientIDFile"},
			{"roomctlClientIDFile", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n", "human.roomctlClientIDFile"},
			{"projectIDFile", "  projectIDFile: /etc/room-broker/oidc/project-id\n", "human.projectIDFile"},
			{"origin", "  origin: http://localhost:18080\n", "human.origin"},
			{"groups", "  groups:\n    admin: a\n    member: b\n", "human.groups"},
			{"access", "  access:\n    ttl: 5m\n", "human.access"},
			{"slackLink", "  slackLink:\n    principal: slack-app\n    teamID: T01ABC\n    repository: Smana/ai-native-ref\n", "human.slackLink"},
			{"mcp", "  mcp:\n    enabled: true\n", "human.mcp.enabled"},
			{"sponsored", "  mcp:\n    sponsored:\n      - name: slack-app\n        clientIDFile: /etc/room-broker/sponsored/slack-app\n", "human.mcp.sponsored"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := Load(write(t, localBare+tc.extra)); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("want %q, got %v", tc.want, err)
				}
			})
		}
		if _, err := Load(write(t, strings.Replace(localBare, "mode: local", "mode: bogus", 1))); err == nil ||
			!strings.Contains(err.Error(), `mode "bogus"`) {
			t.Fatalf("an unknown mode: %v", err)
		}
	})
}

// slackLink is human.slackLink with what it needs: the GitHub check and the App as a sponsored
// principal of an enabled /mcp.
const slackLink = access + "  roomctlClientIDFile: /etc/room-broker/oidc/roomctl\n  mcp:\n    enabled: true\n" +
	"    sponsored: [{name: slack-app, clientIDFile: /etc/slack/client-id}]\n" +
	"  slackLink:\n    principal: slack-app\n    teamID: T01ABC\n    repository: Smana/ai-native-ref\n"

// The Slack self-serve link: off by default; on, it names a declared sponsored principal and the
// App's one workspace, and needs the GitHub check, since the page shows the account's login.
func TestLoadSlackLink(t *testing.T) {
	if c, err := Load(write(t, valid)); err != nil || c.Human.SlackLink != nil {
		t.Fatalf("off by default: %+v %v", c.Human.SlackLink, err)
	}
	c, err := Load(write(t, valid+slackLink+"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"))
	if err != nil || c.Human.SlackLink == nil || c.Human.SlackLink.Principal != "slack-app" || c.Human.SlackLink.TeamID != "T01ABC" {
		t.Fatalf("%+v %v", c.Human.SlackLink, err)
	}
	for name, c := range map[string]struct{ body, want string }{
		"an undeclared principal": {strings.Replace(slackLink, "principal: slack-app", "principal: other", 1), "human.slackLink.principal"},
		"a bad team":              {strings.Replace(slackLink, "teamID: T01ABC", "teamID: x", 1), "human.slackLink.teamID"},
		"no repository":           {strings.Replace(slackLink, "    repository: Smana/ai-native-ref\n", "", 1), "human.slackLink.repository"},
		"no GitHub check":         {strings.Replace(slackLink, access, "", 1), "human.slackLink needs human.access"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, valid+c.body+"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// human.slackDecide is human.slackLink's neighbour: off by default; on, it names a declared
// sponsored principal and one workspace, and needs the GitHub check, since the route resolves the
// linked human's login.
const slackDecide = access + "  roomctlClientIDFile: /etc/room-broker/oidc/roomctl\n  mcp:\n    enabled: true\n" +
	"    sponsored: [{name: slack-app, clientIDFile: /etc/slack/client-id}]\n" +
	"  slackDecide:\n    principal: slack-app\n    teamID: T01ABC\n"

// decideConfig is slackDecide with what a sponsored principal and an enabled /mcp already need:
// valid's config has no factoryURL, and human.mcp.sponsored refuses to load without one.
const decideConfig = slackDecide + "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"

func TestLoadSlackDecide(t *testing.T) {
	if c, err := Load(write(t, valid)); err != nil || c.Human.SlackDecide != nil {
		t.Fatalf("off by default: %+v %v", c.Human.SlackDecide, err)
	}
	c, err := Load(write(t, valid+decideConfig))
	if err != nil || c.Human.SlackDecide == nil || c.Human.SlackDecide.Principal != "slack-app" || c.Human.SlackDecide.TeamID != "T01ABC" {
		t.Fatalf("%+v %v", c.Human.SlackDecide, err)
	}
	for name, c := range map[string]struct{ body, want string }{
		"an undeclared principal": {strings.Replace(decideConfig, "principal: slack-app", "principal: other", 1), "human.slackDecide.principal"},
		"a bad team":              {strings.Replace(decideConfig, "teamID: T01ABC", "teamID: x", 1), "human.slackDecide.teamID"},
		"no GitHub check":         {strings.Replace(decideConfig, access, "", 1), "human.slackDecide needs human.access"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, valid+c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
	// mode local has no sponsored principal and no GitHub check to resolve a login with, so it
	// refuses the switch on its own key. localConfig is the existing local fixture, not valid
	// rewritten: a local config carries no issuer, no OAuth client and a loopback publicURL.
	local := strings.Replace(localConfig, "human:\n", "human:\n  slackDecide:\n    principal: slack-app\n    teamID: T01ABC\n", 1)
	if _, err := Load(write(t, local)); err == nil || !strings.Contains(err.Error(), "human.slackDecide") {
		t.Fatalf("mode local: %v", err)
	}
}

func TestLoadSlackStopAndRetry(t *testing.T) {
	if c, err := Load(write(t, valid)); err != nil || c.Human.SlackStop != nil || c.Human.SlackRetry != nil || c.Human.SlackAnswer != nil {
		t.Fatalf("off by default: stop=%+v retry=%+v answer=%+v err=%v", c.Human.SlackStop, c.Human.SlackRetry, c.Human.SlackAnswer, err)
	}
	for _, key := range []string{"slackStop", "slackRetry", "slackAnswer"} {
		t.Run(key, func(t *testing.T) {
			block := strings.Replace(decideConfig, "  slackDecide:\n", "  "+key+":\n", 1)
			c, err := Load(write(t, valid+block))
			if err != nil {
				t.Fatalf("valid %s: %v", key, err)
			}
			got := c.Human.SlackStop
			switch key {
			case "slackRetry":
				got = c.Human.SlackRetry
			case "slackAnswer":
				got = c.Human.SlackAnswer
			}
			if got == nil || got.Principal != "slack-app" || got.TeamID != "T01ABC" {
				t.Fatalf("%s = %+v", key, got)
			}
			for name, tc := range map[string]struct{ body, want string }{
				"an undeclared principal": {strings.Replace(block, "principal: slack-app", "principal: other", 1), "human." + key + ".principal"},
				"a bad team":              {strings.Replace(block, "teamID: T01ABC", "teamID: x", 1), "human." + key + ".teamID"},
				"no GitHub check":         {strings.Replace(block, access, "", 1), "human." + key + " needs human.access"},
			} {
				t.Run(name, func(t *testing.T) {
					if _, err := Load(write(t, valid+tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("got %v, want %q", err, tc.want)
					}
				})
			}
			local := strings.Replace(localConfig, "human:\n", "human:\n  "+key+":\n    principal: slack-app\n    teamID: T01ABC\n", 1)
			if _, err := Load(write(t, local)); err == nil || !strings.Contains(err.Error(), "human."+key) {
				t.Fatalf("mode local: %v", err)
			}
		})
	}
}

// human.slackIntents is the classifier's switch: off by default; on, it names a declared sponsored
// principal, one workspace and the gateway route, and every bound has a default (SI3, SI13, SI18).
const slackIntentsBlock = access + "  roomctlClientIDFile: /etc/room-broker/oidc/roomctl\n  mcp:\n    enabled: true\n" +
	"    sponsored: [{name: slack-app, clientIDFile: /etc/slack/client-id}]\n" +
	"  slackIntents:\n    principal: slack-app\n    teamID: T01ABC\n    url: http://gw/v1\n    apiKeyFile: /etc/classifier/key\n"

const intentsConfig = slackIntentsBlock + "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"

func TestSlackIntentsDefaults(t *testing.T) {
	if c, err := Load(write(t, valid)); err != nil {
		t.Fatal(err)
	} else if _, on := c.SlackIntents(); on {
		t.Fatal("slackIntents is on by default")
	}
	cfg, err := Load(write(t, valid+intentsConfig))
	if err != nil {
		t.Fatal(err)
	}
	got, on := cfg.SlackIntents()
	if !on {
		t.Fatal("the block is set and reads as off")
	}
	if got.MinConfidence != 0.7 || got.ConfirmTTL.Duration != 10*time.Minute || got.MaxInputChars != 2000 ||
		got.DailyCalls != 500 || got.PerUserPerHour != 20 || got.RetentionDays != 30 ||
		got.Model != ClassifyModel || got.Deadline.Duration != 5*time.Second {
		t.Fatalf("defaults = %+v", got)
	}
}

func TestSlackIntentsRefusals(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"a principal that is not sponsored": {strings.Replace(intentsConfig, "principal: slack-app\n    teamID: T01ABC\n    url", "principal: other\n    teamID: T01ABC\n    url", 1), "human.slackIntents.principal"},
		"a bad team":                        {strings.Replace(intentsConfig, "teamID: T01ABC", "teamID: x", 1), "human.slackIntents.teamID"},
		"minConfidence above one":           {strings.Replace(intentsConfig, "url: http://gw/v1", "url: http://gw/v1\n    minConfidence: 1.5", 1), "human.slackIntents.minConfidence"},
		"minConfidence negative":            {strings.Replace(intentsConfig, "url: http://gw/v1", "url: http://gw/v1\n    minConfidence: -0.2", 1), "human.slackIntents.minConfidence"},
		"a confirmTTL under a minute":       {strings.Replace(intentsConfig, "url: http://gw/v1", "url: http://gw/v1\n    confirmTTL: 30s", 1), "human.slackIntents.confirmTTL"},
		"a confirmTTL over an hour":         {strings.Replace(intentsConfig, "url: http://gw/v1", "url: http://gw/v1\n    confirmTTL: 2h", 1), "human.slackIntents.confirmTTL"},
		"maxInputChars under 200":           {strings.Replace(intentsConfig, "url: http://gw/v1", "url: http://gw/v1\n    maxInputChars: 100", 1), "human.slackIntents.maxInputChars"},
		"another model":                     {strings.Replace(intentsConfig, "url: http://gw/v1", "url: http://gw/v1\n    model: tier-frontier", 1), "human.slackIntents.model"},
		"no url":                            {strings.Replace(intentsConfig, "    url: http://gw/v1\n", "", 1), "human.slackIntents.url"},
		"no apiKeyFile":                     {strings.Replace(intentsConfig, "    apiKeyFile: /etc/classifier/key\n", "", 1), "human.slackIntents.apiKeyFile"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, valid+c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
	local := strings.Replace(localConfig, "human:\n", "human:\n  slackIntents:\n    principal: slack-app\n    teamID: T01ABC\n", 1)
	if _, err := Load(write(t, local)); err == nil || !strings.Contains(err.Error(), "human.slackIntents") {
		t.Fatalf("mode local: %v", err)
	}
}

// v0.31.0 serves the maku_ names only, so the one-release switch is gone, and strict decode refuses it.
func TestLoadRefusesTheMetricsSwitch(t *testing.T) {
	for _, body := range []string{valid + "metrics:\n  makuNames: true\n", valid + "metrics:\n  makuNames: false\n"} {
		if _, err := Load(write(t, body)); err == nil {
			t.Fatalf("loaded %q", body)
		}
	}
}

// D6: the broker forwards each human's bearer token to factoryURL, so it is https, or http under
// an explicit factoryInsecure. A broker given http:// alone refuses to start, naming the key.
func TestFactoryURLIsHTTPSUnlessInsecure(t *testing.T) {
	for name, c := range map[string]struct{ body, err string }{
		"unset":                  {"", ""},
		"https":                  {"factoryURL: https://agent-factory.agent-system.svc:8082\n", ""},
		"https with its CA":      {"factoryURL: https://agent-factory.agent-system.svc:8082\nfactoryCAFile: /etc/room-broker/factory-ca/ca.crt\n", ""},
		"http":                   {"factoryURL: http://agent-factory.agent-system.svc:8082\n", "factoryURL: http:// sends human tokens in the clear"},
		"http, insecure opt-out": {"factoryURL: http://agent-factory.agent-system.svc:8082\nfactoryInsecure: true\n", ""},
		"another scheme":         {"factoryURL: ftp://agent-factory.agent-system.svc:8082\n", `factoryURL: scheme "ftp" is not https`},
		"no host":                {"factoryURL: https:///v1\n", "factoryURL: must be an absolute https URL"},
		"userinfo":               {"factoryURL: https://u:p@agent-factory.agent-system.svc:8082\n", "factoryURL: must be an absolute https URL"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Load(write(t, valid+c.body))
			switch {
			case c.err == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
				t.Fatalf("err = %v, want one naming %q", err, c.err)
			case name == "https with its CA" && cfg.FactoryCAFile != "/etc/room-broker/factory-ca/ca.crt":
				t.Fatalf("factoryCAFile = %q", cfg.FactoryCAFile)
			case name == "http, insecure opt-out" && !cfg.FactoryInsecure:
				t.Fatal("factoryInsecure not read")
			}
		})
	}
}

// The keys land with the code that reads them, and a bad one fails the rollout, not the first call.
func TestIntakePlanConfig(t *testing.T) {
	intake := func(plan string) string {
		return valid + "\n  intake:\n    plan:\n" + plan // appended under human:
	}
	for name, body := range map[string]string{
		"a model, not the alias":    intake("      enabled: true\n      model: glm-5.3\n      url: http://gw/v1\n      apiKeyFile: /k\n"),
		"a deadline over the bound": intake("      enabled: true\n      model: tier-frontier\n      url: http://gw/v1\n      apiKeyFile: /k\n      deadline: 30s\n"),
		"a third fallback":          intake("      fallback: template\n"),
		"a duplicated key":          intake("      enabled: true\n      enabled: false\n"),
		"the removed class table":   intake("      classes:\n        docs-links:\n          roles: [implementer]\n          ceilingUSD: 2\n          source: class:docs-links.taskUSD\n"),
		"a repository that is not":  intake("      repositories: [not-a-repo]\n"),
		"enabled with no key file":  intake("      enabled: true\n      url: http://gw/v1\n      model: tier-frontier\n"),
	} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	cfg, err := Load(write(t, valid+"\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n"+
		"  access:\n    ttl: 5m\n"+githubLink+
		"  intake:\n    plan:\n"+
		"      enabled: true\n      url: http://model-gateway.maku.svc.cluster.local:8082/clients/planner/v1\n"+
		"      apiKeyFile: /etc/room-broker/planner/api-key\n      repositories: [Smana/ai-native-ref]\n"+
		"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.IntakePlan()
	if p.Model != "tier-frontier" || p.Deadline.Duration != 20*time.Second || p.DailyPlans != 50 || p.MaxRounds != 10 || p.Fallback != "off" {
		t.Fatalf("%+v", p)
	}
	// Disabled, the keys may be absent entirely: `tier-frontier` is required only of a planner that runs.
	if _, err := Load(write(t, valid+"\n  intake:\n    plan:\n      enabled: false\n")); err != nil {
		t.Fatalf("disabled with no route: %v", err)
	}
}

// Off by default: no block means no planner, and the defaults a caller reads are the switch-off ones.
func TestIntakePlanIsOffByDefault(t *testing.T) {
	cfg, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.IntakePlan()
	if p.Enabled || p.URL != "" || p.APIKeyFile != "" || len(p.Repositories) != 0 {
		t.Fatalf("a config with no block must serve no planner: %+v", p)
	}
	if p.Model != "tier-frontier" || p.Deadline.Duration != 20*time.Second || p.DailyPlans != 50 || p.MaxRounds != 10 || p.Fallback != "off" {
		t.Fatalf("%+v", p)
	}
	// Unset, no effort is defaulted: the request carries no reasoning_effort and the model's own
	// default stands.
	if p.ReasoningEffort != "" {
		t.Fatalf("reasoningEffort defaulted to %q", p.ReasoningEffort)
	}
}

// Every rule the brief names, on its own, with the field it is about: the route is a route whether
// or not the switch is on yet.
func TestIntakePlanRefusesEveryBadValue(t *testing.T) {
	intake := func(plan string) string { return valid + "\n  intake:\n    plan:\n" + plan }
	for name, c := range map[string]struct{ body, want string }{
		"a repository twice":                {intake("      repositories: [Smana/a, smana/A]\n"), "declared twice"},
		"a route with no scheme":            {intake("      url: gw/v1\n"), "http(s)"},
		"a route with userinfo":             {intake("      url: http://u:p@gw/v1\n"), "userinfo"},
		"a route that is not http":          {intake("      url: grpc://gw:8080/v1\n"), "http(s)"},
		"a deadline over the bound":         {intake("      deadline: 21s\n"), "deadline"},
		"a negative daily cap":              {intake("      dailyPlans: -1\n"), "dailyPlans"},
		"a negative revision cap":           {intake("      maxRounds: -1\n"), "maxRounds"},
		"the alias, while switched off":     {intake("      model: glm-5.3\n"), "tier-frontier"},
		"an unknown reasoning effort":       {intake("      reasoningEffort: max\n"), "reasoningEffort"},
		"a reasoning effort in capitals":    {intake("      reasoningEffort: Low\n"), "reasoningEffort"},
		"internal enabled with no url":      {intake("      internal:\n        enabled: true\n        apiKeyFile: /k\n"), "human.intake.plan.internal.url"},
		"internal enabled with no key file": {intake("      internal:\n        enabled: true\n        url: http://gw/clients/planner-internal/v1\n"), "human.intake.plan.internal.apiKeyFile"},
		"internal url with userinfo":        {intake("      internal:\n        url: http://u:p@gw/v1\n"), "human.intake.plan.internal.url"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
	for name, c := range map[string]struct {
		body string
		want func(PlanConfig) bool
	}{
		"the deadline at its bound": {intake("      deadline: 20s\n"), func(p PlanConfig) bool { return p.Deadline.Duration == 20*time.Second }},
		"one plan a day":            {intake("      dailyPlans: 1\n"), func(p PlanConfig) bool { return p.DailyPlans == 1 }},
		"one revision round":        {intake("      maxRounds: 1\n"), func(p PlanConfig) bool { return p.MaxRounds == 1 }},
		"the degraded composer":     {intake("      fallback: composer\n"), func(p PlanConfig) bool { return p.Fallback == "composer" }},
		"two repositories":          {intake("      repositories: [Smana/a, Smana/b]\n"), func(p PlanConfig) bool { return len(p.Repositories) == 2 }},
		"a low reasoning effort":    {intake("      reasoningEffort: low\n"), func(p PlanConfig) bool { return p.ReasoningEffort == "low" }},
		"a medium reasoning effort": {intake("      reasoningEffort: medium\n"), func(p PlanConfig) bool { return p.ReasoningEffort == "medium" }},
		"a high reasoning effort":   {intake("      reasoningEffort: high\n"), func(p PlanConfig) bool { return p.ReasoningEffort == "high" }},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Load(write(t, c.body))
			if err != nil {
				t.Fatal(err)
			}
			if p := cfg.IntakePlan(); !c.want(p) {
				t.Fatalf("%+v", p)
			}
		})
	}
}

// Local mode has one loopback user and no /mcp to serve the planner on, so the switch is refused by
// name; the block itself may still land, disabled, as it does in every config copy.
func TestHumanLocalModeRefusesThePlanner(t *testing.T) {
	if _, err := Load(write(t, localConfig+"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n")); err == nil ||
		!strings.Contains(err.Error(), "human.intake.plan.enabled: mode local") {
		t.Fatalf("local mode must refuse the planner's switch: %v", err)
	}
	if _, err := Load(write(t, localConfig+"  intake:\n    plan:\n      enabled: false\n")); err != nil {
		t.Fatalf("disabled must land: %v", err)
	}
	// The removed class table is refused in every mode, local included (WF13).
	if _, err := Load(write(t, localConfig+"  intake:\n    plan:\n      classes:\n        docs: {roles: [admin], ceilingUSD: 2, source: class:docs.taskUSD}\n")); err == nil ||
		!strings.Contains(err.Error(), "human.intake.plan.classes") {
		t.Fatalf("local mode must check the class table: %v", err)
	}
}

// A planner that is on has to be one that can answer: the allowlist and the factory's catalog are
// what a plan may name and what it costs, /mcp is the only listener both tools exist on, and human.access
// is the write check the candidate set is drawn from. Each is refused by the field it is about, so
// a switch flipped ahead of its parts fails the rollout rather than every call.
func TestThePlannerNeedsWhatItServes(t *testing.T) {
	// The parts an operator must land, one per line, in the shape ai-native-ref's copy will carry.
	parts := []struct{ name, want string }{
		{"the factory's catalog", "human.intake.plan: the planner needs factoryURL"},
		{"the /mcp listener", "human.intake.plan.enabled needs human.mcp.enabled"},
		{"the write check", "human.intake.plan.enabled needs human.access"},
	}
	base := valid + "\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n" +
		"  access:\n    ttl: 5m\n" + githubLink +
		"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n" +
		"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
	if _, err := Load(write(t, base)); err != nil {
		t.Fatalf("the parts together must load without plan.repositories (WF12): %v", err)
	}
	for _, c := range parts {
		t.Run(c.name, func(t *testing.T) {
			// The part's own line is replaced by the one that removes it, so every other part stays.
			without := base
			switch c.name {
			case "the factory's catalog":
				without = strings.Replace(base, "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n", "", 1)
			case "the /mcp listener":
				without = strings.Replace(base, "  mcp:\n    enabled: true\n", "  mcp:\n    enabled: false\n", 1)
			case "the write check":
				without = strings.Replace(base, "  access:\n    ttl: 5m\n"+githubLink, "", 1)
			}
			if without == base {
				t.Fatalf("%s: the fixture does not carry the part", c.name)
			}
			if _, err := Load(write(t, without)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
}

func TestPlanRepositoriesNarrowsOptionalInConfig(t *testing.T) {
	base := "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n" + valid +
		"\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n" +
		"  access:\n    ttl: 5m\n" + githubLink +
		"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n"
	cfg, err := Load(write(t, base))
	if err != nil {
		t.Fatalf("planner enabled without repositories must load: %v", err)
	}
	if len(cfg.IntakePlan().Repositories) != 0 {
		t.Fatalf("repositories = %v, want empty", cfg.IntakePlan().Repositories)
	}
	narrowed, err := Load(write(t, base+"      repositories: [acme/a, acme/b]\n"))
	if err != nil || !slices.Equal(narrowed.IntakePlan().Repositories, []string{"acme/a", "acme/b"}) {
		t.Fatalf("narrowed = %v, %v", narrowed.IntakePlan().Repositories, err)
	}
	if _, err := Load(write(t, base+"      repositories: [bad]\n")); err == nil || !strings.Contains(err.Error(), "human.intake.plan.repositories[0]") {
		t.Fatalf("bad entry must fail: %v", err)
	}
}

// Task 6: roomTools.auth is key (the default: a gateway injects ROOMS_MCP_KEY and the verified
// subject) or tokenreview (the broker verifies the run's own token). tokenreview needs a run issuer
// in mode tokenreview: its subject patterns are the ones :8090 maps a verified subject through.
func TestRoomToolsAuth(t *testing.T) {
	tr := replaceRunIssuers(valid, "runIssuers:\n  - mode: tokenreview\n    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'\n")
	for _, tc := range []struct {
		name, body, want string
	}{
		{"no block is key", valid, RoomToolsAuthKey},
		{"no auth is key", valid + "roomTools: {enabled: true}\n", RoomToolsAuthKey},
		{"key is explicit", valid + "roomTools: {auth: key}\n", RoomToolsAuthKey},
		{"tokenreview over a tokenreview run issuer", tr + "roomTools: {auth: tokenreview}\n", RoomToolsAuthTokenReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(write(t, tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.RoomToolsAuth(); got != tc.want {
				t.Fatalf("roomTools auth = %q, want %q", got, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, body string }{
		{"an unknown auth", valid + "roomTools: {auth: oauth}\n"},
		{"tokenreview with only a jwks run issuer", valid + "roomTools: {auth: tokenreview}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(write(t, tc.body)); err == nil || !strings.Contains(err.Error(), "roomTools.auth") {
				t.Fatalf("want a roomTools.auth refusal, got %v", err)
			}
		})
	}
}

// Hardening H3: roomTools.pushRepositories is the broker's own gate on output_push, beside the
// run's annotation. An absent or empty list serves no push; an entry is owner/name.
func TestRoomToolsPushRepositories(t *testing.T) {
	for _, body := range []string{valid, valid + "roomTools: {pushRepositories: []}\n"} {
		c, err := Load(write(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.PushRepositories(); len(got) != 0 {
			t.Fatalf("push repositories %v", got)
		}
	}
	c, err := Load(write(t, valid+"roomTools: {pushRepositories: [Smana/ai-native-ref]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.PushRepositories(); len(got) != 1 || got[0] != "Smana/ai-native-ref" {
		t.Fatalf("push repositories %v", got)
	}
	for _, bad := range []string{"ai-native-ref", "Smana/", "/x", "a/b/c", "' Smana/x'"} {
		if _, err := Load(write(t, valid+"roomTools: {pushRepositories: ["+bad+"]}\n")); err == nil ||
			!strings.Contains(err.Error(), "roomTools.pushRepositories") {
			t.Fatalf("%s: want a roomTools.pushRepositories refusal, got %v", bad, err)
		}
	}
}

// EX11: roomTools.knowledge is RunLore's MCP endpoint. Unset, nothing is served; set, its defaults
// are kb_search and kb_get for triagers, 10 s and 64 KiB, and every bound is checked with its key named.
func TestRoomToolsKnowledge(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if k := c.Knowledge(); k.URL != "" {
		t.Fatalf("unset: %+v", k)
	}
	c, err = Load(write(t, valid+"roomTools:\n  knowledge:\n    url: http://runlore.runlore.svc.cluster.local:8080/mcp\n"))
	if err != nil {
		t.Fatal(err)
	}
	k := c.Knowledge()
	if k.URL != "http://runlore.runlore.svc.cluster.local:8080/mcp" || strings.Join(k.Tools, ",") != "kb_search,kb_get" ||
		strings.Join(k.Roles, ",") != "triager" || k.Timeout.Duration != 10*time.Second || k.MaxBytes != 65536 {
		t.Fatalf("defaults: %+v", k)
	}
	for _, ok := range []string{
		"url: http://runlore.runlore.svc:8080/mcp",
		"url: https://kb.example.com/mcp",
		"url: http://runlore.runlore.svc.cluster.local:8080/mcp\n    tools: [kb_get]\n    roles: [triager, reviewer]\n    timeout: 1s\n    maxBytes: 262144",
	} {
		if _, err := Load(write(t, valid+"roomTools:\n  knowledge:\n    "+ok+"\n")); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, tc := range []struct{ body, key string }{
		{"url: http://runlore.example.com/mcp", "roomTools.knowledge.url"},
		{"url: ftp://runlore.runlore.svc/mcp", "roomTools.knowledge.url"},
		{"url: https://user:pw@kb.example.com/mcp", "roomTools.knowledge.url"},
		{"url: https://kb.example.com/mcp\n    tools: [kb_delete]", "roomTools.knowledge.tools"},
		{"url: https://kb.example.com/mcp\n    tools: []", "roomTools.knowledge.tools"},
		{"url: https://kb.example.com/mcp\n    roles: [scoper]", "roomTools.knowledge.roles"},
		{"url: https://kb.example.com/mcp\n    timeout: 500ms", "roomTools.knowledge.timeout"},
		{"url: https://kb.example.com/mcp\n    timeout: 13s", "roomTools.knowledge.timeout"},
		{"url: https://kb.example.com/mcp\n    maxBytes: 262145", "roomTools.knowledge.maxBytes"},
		{"tools: [kb_search]", "roomTools.knowledge.url"},
	} {
		if _, err := Load(write(t, valid+"roomTools:\n  knowledge:\n    "+tc.body+"\n")); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%s: want a %s refusal, got %v", tc.body, tc.key, err)
		}
	}
	// A refused URL is never quoted: it may carry credentials or a query token.
	if _, err := Load(write(t, valid+"roomTools:\n  knowledge:\n    url: http://kb:s3cr3t@kb.example.com/mcp?token=t0k3n\n")); err == nil ||
		strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "t0k3n") {
		t.Fatalf("want a refusal that quotes no credential, got %v", err)
	}
	if _, err := Load(write(t, valid+"roomTools:\n  knowledge:\n    url: https://kb.example.com/mcp\n    token: x\n")); err == nil {
		t.Fatal("an unknown knowledge key decoded")
	}
}

// v4 MR16: the broker reads the same coordination switch as the factory, strictly and with the same
// defaults: off, public only, two children. A mode other than off needs the planner it plans through.
func TestCoordinationConfig(t *testing.T) {
	cfg, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.Coordination; c.Mode != "off" || c.MaxChildren != 2 || !c.EffectivePublicOnly() {
		t.Fatalf("omitted: %+v", c)
	}
	planner := valid + "\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n" +
		"  access:\n    ttl: 5m\n" + githubLink +
		"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n" +
		"      repositories: [Smana/a, Smana/b]\n" +
		"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
	for _, mode := range []string{"plan", "execute", "off"} {
		cfg, err := Load(write(t, planner+"coordination:\n  mode: "+mode+"\n  publicOnly: true\n  maxChildren: 2\n"))
		if err != nil || cfg.Coordination.Mode != mode {
			t.Fatalf("%s: %+v %v", mode, cfg.Coordination, err)
		}
	}
	for name, body := range map[string]string{
		"a mode that is none":         planner + "coordination:\n  mode: bogus\n",
		"one child":                   planner + "coordination:\n  mode: plan\n  maxChildren: 1\n",
		"three children":              planner + "coordination:\n  mode: plan\n  maxChildren: 3\n",
		"private repositories":        planner + "coordination:\n  mode: plan\n  publicOnly: false\n",
		"an unknown key":              planner + "coordination:\n  mode: plan\n  slack: true\n",
		"a key written twice":         planner + "coordination:\n  mode: plan\n  mode: off\n",
		"the block written twice":     planner + "coordination:\n  mode: plan\ncoordination:\n  mode: off\n",
		"plan without the planner":    valid + "coordination:\n  mode: plan\n",
		"execute without the planner": valid + "coordination:\n  mode: execute\n",
	} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), "coordination") && !strings.Contains(err.Error(), "duplicate") &&
			!strings.Contains(err.Error(), "already set") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A sponsored principal's repositories are its upper bound into a coordination family (v4 MR13):
// owner/name shapes, each once.
func TestSponsoredConfigRepositoriesValidateAndKeyByPrincipal(t *testing.T) {
	base := access + "  roomctlClientIDFile: /etc/room-broker/oidc/roomctl\n  mcp:\n    enabled: true\n" +
		"    sponsored: [{name: slack-app, clientIDFile: /etc/slack/client-id, repositories: %s}]\n" +
		"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
	c, err := Load(write(t, valid+fmt.Sprintf(base, "[acme/api, acme/web]")))
	if err != nil {
		t.Fatal(err)
	}
	got := c.Human.MCP.SponsoredRepositories()
	if !got["system:slack-app"]["acme/api"] || !got["system:slack-app"]["acme/web"] || len(got["system:slack-app"]) != 2 {
		t.Fatalf("%v", got)
	}
	for name, repos := range map[string]string{"a bad shape": "[acme]", "a duplicate": "[acme/api, acme/api]"} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, valid+fmt.Sprintf(base, repos))); err == nil || !strings.Contains(err.Error(), "human.mcp.sponsored.slack-app.repositories") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

// Stage 6: the broker reads the factory's policyManagement key, off by default; promotion needs the
// factory, whose evidence it serves, and operators are GitHub logins.
func TestPolicyManagementConfig(t *testing.T) {
	cfg, err := Load(write(t, valid))
	// Omitted is stage manage (MR9), and a broker without factoryURL still starts: it serves no
	// promotion page.
	if err != nil || !cfg.PolicyManagement.Manages() || len(cfg.PolicyManagement.Operators) != 0 || cfg.FactoryURL != "" {
		t.Fatalf("omitted: %+v %v", cfg.PolicyManagement, err)
	}
	factory := "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
	cfg, err = Load(write(t, valid+factory+"policyManagement:\n  stage: manage\n  operators: [Smana]\n"))
	if err != nil || !cfg.PolicyManagement.Manages() || !cfg.PolicyManagement.IsOperator("smana") {
		t.Fatalf("%+v %v", cfg.PolicyManagement, err)
	}
	for name, body := range map[string]string{
		"manage without the factory":   valid + "policyManagement:\n  stage: manage\n",
		"an operator that is no login": valid + factory + "policyManagement:\n  operators: [\"not a login\"]\n",
		"removed promotion switch":     valid + factory + "policyManagement:\n  promotion: true\n",
		"an unknown key":               valid + factory + "policyManagement:\n  promote: true\n",
	} {
		if _, err := Load(write(t, body)); err == nil || !strings.Contains(err.Error(), "promot") && !strings.Contains(err.Error(), "operators") && !strings.Contains(err.Error(), "policyManagement") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// v4 D8: the human block's presets. No preset is the zitadel deployment of today, byte for byte;
// generic reads any OIDC issuer, its roles claim configured.
func TestHumanPresets(t *testing.T) {
	zitadel := strings.Replace(valid, "  jwksURL: https://auth.example.test/oauth/v2/keys\n", "", 1)
	generic := strings.NewReplacer(
		"  jwksURL: https://auth.example.test/oauth/v2/keys\n", "",
		"  projectIDFile: /etc/room-broker/oidc/project-id\n", "  preset: generic\n  rolesClaim: /realm_access/roles\n",
	).Replace(valid)
	t.Run("no preset is zitadel, token use access", func(t *testing.T) {
		c, err := Load(write(t, valid))
		if err != nil || c.Human.EffectivePreset() != PresetZITADEL || c.Human.EffectiveTokenUse() != TokenUseAccess {
			t.Fatalf("%v %q %q", err, c.Human.EffectivePreset(), c.Human.EffectiveTokenUse())
		}
	})
	t.Run("an https issuer needs no jwksURL: discovery names it", func(t *testing.T) {
		if _, err := Load(write(t, zitadel)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("generic defaults to token use id", func(t *testing.T) {
		c, err := Load(write(t, generic))
		if err != nil || c.Human.EffectivePreset() != PresetGeneric || c.Human.EffectiveTokenUse() != TokenUseID {
			t.Fatalf("%v %+v", err, c.Human)
		}
	})
	t.Run("generic with token use access and an audience", func(t *testing.T) {
		if _, err := Load(write(t, generic+"  tokenUse: access\n  audience: https://api.rooms.example\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(write(t, generic+"  tokenUse: access\n  audienceFile: /etc/room-broker/oidc/audience\n")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("generic with scopes", func(t *testing.T) {
		c, err := Load(write(t, generic+"  scopes: [groups]\n"))
		if err != nil || len(c.Human.Scopes) != 1 {
			t.Fatalf("%v %+v", err, c.Human.Scopes)
		}
	})
	t.Run("a generic sponsored principal with an audience and Okta's cid", func(t *testing.T) {
		body := generic + "  audience: api://rooms\n" + sponsoredMCP + "    sponsoredClientClaim: cid\n" +
			"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
		c, err := Load(write(t, body))
		if err != nil || c.Human.MCP.SponsoredClientClaim != "cid" {
			t.Fatalf("%v %+v", err, c.Human.MCP)
		}
	})
	for _, c := range []struct {
		name, body, want string
	}{
		{"an unknown preset", valid + "  preset: okta\n", `human.preset: "okta" is not zitadel or generic`},
		{"an unknown token use", generic + "  tokenUse: refresh\n", `human.tokenUse: "refresh" is not id or access`},
		{"generic without rolesClaim", strings.Replace(generic, "  rolesClaim: /realm_access/roles\n", "", 1),
			"human.rolesClaim: is required with preset generic (the claim holding groups.admin and groups.member)"},
		{"generic with projectIDFile", generic + "  projectIDFile: /p\n",
			"human.projectIDFile: the zitadel preset's; use human.audienceFile with tokenUse access"},
		{"generic access without an audience", generic + "  tokenUse: access\n",
			"human.audience, human.audienceFile: tokenUse access needs exactly one"},
		{"generic access with both audiences", generic + "  tokenUse: access\n  audience: a\n  audienceFile: /a\n",
			"human.audience, human.audienceFile: set one, not both"},
		{"zitadel with an audience", valid + "  audience: a\n", "human.audience: the zitadel preset's audience is human.projectIDFile"},
		{"zitadel with an audience file", valid + "  audienceFile: /a\n", "human.audienceFile: the zitadel preset's audience is human.projectIDFile"},
		{"zitadel with token use id", valid + "  tokenUse: id\n", "human.tokenUse: the zitadel preset uses access"},
		{"zitadel still needs its project", strings.Replace(valid, "  projectIDFile: /etc/room-broker/oidc/project-id\n", "", 1),
			"human.projectIDFile: is required"},
		{"a malformed pointer", strings.Replace(generic, "/realm_access/roles", "/realm~2access", 1),
			"human.rolesClaim: not a claim name or an RFC 6901 pointer"},
		{"an empty scope", generic + "  scopes: ['']\n", "human.scopes: an empty or spaced scope"},
		{"no jwksURL and an http issuer", strings.Replace(zitadel, "issuer: https://auth.example.test", "issuer: http://auth.example.test", 1),
			"human: jwksURL must be an absolute https:// URL"},
		{"a sponsored client claim outside the allowlist", generic + "  audience: api://rooms\n" + sponsoredMCP + "    sponsoredClientClaim: sub\n",
			`human.mcp.sponsoredClientClaim: "sub" is not cid, azp, client_id or appid`},
		{"a sponsored client claim under zitadel", valid + sponsoredMCP + "    sponsoredClientClaim: cid\n",
			"human.mcp.sponsoredClientClaim: the zitadel preset names the client in azp or client_id"},
		{"a generic sponsored principal without an audience", generic + sponsoredMCP,
			"human.mcp.sponsored needs human.audience or human.audienceFile with preset generic"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(write(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
}

const sponsoredMCP = `  roomctlClientIDFile: /etc/room-broker/oidc/cli-client-id
  mcp:
    enabled: true
    sponsored:
      - name: slack-app
        clientIDFile: /etc/room-broker/sponsored/slack-app
`

// githubLink is human.githubLink with its two files.
const githubLink = "  githubLink:\n    clientIDFile: /etc/room-broker/github-link/client_id\n    clientSecretFile: /etc/room-broker/github-link/client_secret\n"

// The GitHub account link (v4 D8): off by default; on, its client's two files, github.com unless
// webURL names a GHES, and an activeWindow of 168h unless set, at most 720h. Mode local refuses it.
func TestLoadGitHubLink(t *testing.T) {
	if c, err := Load(write(t, valid)); err != nil || c.Human.GitHubLink != nil {
		t.Fatalf("off by default: %+v %v", c.Human.GitHubLink, err)
	}
	c, err := Load(write(t, valid+githubLink))
	if err != nil || c.Human.GitHubLink == nil || c.Human.GitHubLink.WebURL != "https://github.com" ||
		c.Human.GitHubLink.ActiveWindow.Duration != 168*time.Hour || c.Human.GitHubLink.ClientSecretFile != "/etc/room-broker/github-link/client_secret" {
		t.Fatalf("the defaults: %+v %v", c.Human.GitHubLink, err)
	}
	c, err = Load(write(t, valid+githubLink+"    webURL: https://ghes.example.test\n    activeWindow: 720h\n"))
	if err != nil || c.Human.GitHubLink.WebURL != "https://ghes.example.test" || c.Human.GitHubLink.ActiveWindow.Duration != 720*time.Hour {
		t.Fatalf("a GHES and the longest window: %+v %v", c.Human.GitHubLink, err)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"no client id":       {strings.Replace(githubLink, "    clientIDFile: /etc/room-broker/github-link/client_id\n", "", 1), "human.githubLink.clientIDFile"},
		"no client secret":   {strings.Replace(githubLink, "    clientSecretFile: /etc/room-broker/github-link/client_secret\n", "", 1), "human.githubLink.clientSecretFile"},
		"plain http":         {githubLink + "    webURL: http://ghes.example.test\n", "human.githubLink.webURL"},
		"credentials":        {githubLink + "    webURL: https://u:p@ghes.example.test\n", "human.githubLink.webURL"},
		"a path":             {githubLink + "    webURL: https://ghes.example.test/x\n", "human.githubLink.webURL"},
		"a window over 720h": {githubLink + "    activeWindow: 721h\n", "human.githubLink.activeWindow"},
		"a negative window":  {githubLink + "    activeWindow: -1h\n", "human.githubLink.activeWindow"},
		"an unknown key":     {githubLink + "    token: x\n", "token"},
		"an http publicURL":  {githubLink + "", "publicURL"},
	} {
		t.Run(name, func(t *testing.T) {
			body := valid + tc.body
			if name == "an http publicURL" {
				body = strings.Replace(body, "publicURL: https://rooms.priv.aws.ogenki.io", "publicURL: http://rooms.priv.aws.ogenki.io", 1)
			}
			_, err := Load(write(t, body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := Load(write(t, localBare+githubLink)); err == nil || !strings.Contains(err.Error(), "human.githubLink: mode local takes no githubLink") {
		t.Fatalf("mode local: %v", err)
	}
}

func TestLoadGitHubApprove(t *testing.T) {
	const githubApprove = "  githubApprove:\n    clientIDFile: /etc/room-broker/github-approve/client_id\n    clientSecretFile: /etc/room-broker/github-approve/client_secret\n"
	if c, err := Load(write(t, valid+githubLink)); err != nil || c.Human.GitHubApprove != nil {
		t.Fatalf("off by default: %+v %v", c.Human.GitHubApprove, err)
	}
	c, err := Load(write(t, valid+githubLink+githubApprove))
	if err != nil || c.Human.GitHubApprove == nil || c.Human.GitHubApprove.WebURL != "https://github.com" ||
		c.Human.GitHubApprove.ClientSecretFile != "/etc/room-broker/github-approve/client_secret" {
		t.Fatalf("defaults: %+v %v", c.Human.GitHubApprove, err)
	}
	// Inherits githubLink.webURL when unset.
	c, err = Load(write(t, valid+githubLink+"    webURL: https://ghes.example.test\n"+githubApprove))
	if err != nil || c.Human.GitHubApprove.WebURL != "https://ghes.example.test" {
		t.Fatalf("inherited GHES webURL: %+v %v", c.Human.GitHubApprove, err)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"without githubLink": {githubApprove, "human.githubApprove needs human.githubLink"},
		"no client id":       {githubLink + strings.Replace(githubApprove, "    clientIDFile: /etc/room-broker/github-approve/client_id\n", "", 1), "human.githubApprove.clientIDFile"},
		"no client secret":   {githubLink + strings.Replace(githubApprove, "    clientSecretFile: /etc/room-broker/github-approve/client_secret\n", "", 1), "human.githubApprove.clientSecretFile"},
		"plain http":         {githubLink + githubApprove + "    webURL: http://ghes.example.test\n", "human.githubApprove.webURL"},
		"credentials":        {githubLink + githubApprove + "    webURL: https://u:p@ghes.example.test\n", "human.githubApprove.webURL"},
		"a path":             {githubLink + githubApprove + "    webURL: https://ghes.example.test/x\n", "human.githubApprove.webURL"},
		"an unknown key":     {githubLink + githubApprove + "    token: x\n", "token"},
		"an http publicURL":  {githubLink + githubApprove, "publicURL"},
	} {
		t.Run(name, func(t *testing.T) {
			body := valid + tc.body
			if name == "an http publicURL" {
				body = strings.Replace(body, "publicURL: https://rooms.priv.aws.ogenki.io", "publicURL: http://rooms.priv.aws.ogenki.io", 1)
			}
			_, err := Load(write(t, body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := Load(write(t, localBare+githubApprove)); err == nil || !strings.Contains(err.Error(), "human.githubApprove: mode local takes no githubApprove") {
		t.Fatalf("mode local: %v", err)
	}
}

// v4 step 8 PR F (D8): the GitHub account link is human.access's only source. Access needs the
// link, and the ZITADEL reader's readerFile is refused by name, pointing at the link.
func TestLoadAccessFromTheGitHubLink(t *testing.T) {
	c, err := Load(write(t, valid+"  access:\n    ttl: 2m\n"+githubLink))
	if err != nil || c.Human.Access == nil || c.Human.GitHubLink == nil {
		t.Fatalf("access from the link: %+v %v", c.Human.Access, err)
	}
	if _, err := Load(write(t, valid+"  access:\n    ttl: 2m\n")); err == nil || !strings.Contains(err.Error(), "human.access: needs human.githubLink") {
		t.Fatalf("no link: %v", err)
	}
	for _, body := range []string{
		"  access:\n    readerFile: /etc/room-broker/zitadel-reader/reader.json\n    ttl: 2m\n" + githubLink,
		"  access:\n    readerFile: \"\"\n",
	} {
		_, err := Load(write(t, valid+body))
		if err == nil || !strings.Contains(err.Error(), "human.access.readerFile was removed in v4 step 8") || !strings.Contains(err.Error(), "set human.githubLink") {
			t.Fatalf("readerFile: %v, want it refused naming human.githubLink", err)
		}
	}
	if _, err := Load(write(t, valid+"  access:\n    ttl: 2m\n    pat: x\n"+githubLink)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("an unknown access key: %v", err)
	}
}

// v4 D24: the broker's preflight bound, decoded strictly and bounded.
func TestPreflightConfig(t *testing.T) {
	c, err := Load(write(t, valid+"preflight: {timeout: 5s}\n"))
	if err != nil || c.Preflight.Timeout.Duration != 5*time.Second {
		t.Fatalf("%v %+v", err, c.Preflight)
	}
	for _, bad := range []string{"preflight: {timeout: 31s}\n", "preflight: {timeout: 100ms}\n", "preflight: {checks: 1}\n"} {
		if _, err := Load(write(t, valid+bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// WF13: human.intake.plan.classes is refused, naming its replacement: the factory's catalog names
// the workflows, and with a factoryURL the planner needs no class table.
func TestPlanClassesRemoved(t *testing.T) {
	base := valid + "\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n" +
		"  access:\n    ttl: 5m\n" + githubLink +
		"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n" +
		"      repositories: [Smana/ai-native-ref]\n"
	const classes = "      classes:\n        docs-links: {roles: [implementer], ceilingUSD: 2, source: class:docs-links.taskUSD}\n"
	const factory = "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
	if _, err := Load(write(t, base+classes+factory)); err == nil ||
		!strings.Contains(err.Error(), "human.intake.plan.classes: removed, the factory's catalog names the workflows") ||
		!strings.Contains(err.Error(), "https://maku.build/docs/operate/upgrading/") {
		t.Fatalf("the class table: %v", err)
	}
	if _, err := Load(write(t, base+factory)); err != nil {
		t.Fatalf("the catalog alone: %v", err)
	}
}

func TestStartDefaultsOnWithPlanner(t *testing.T) {
	base := valid + "\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n" +
		"  access:\n    ttl: 5m\n" + githubLink +
		"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n" +
		"      repositories: [Smana/ai-native-ref]\n" +
		"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
	cfg, err := Load(write(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Human.MCP.Start.Default == nil || !*cfg.Human.MCP.Start.Default {
		t.Fatalf("Start.Default = %v, want true with planner enabled", cfg.Human.MCP.Start.Default)
	}
	if len(cfg.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", cfg.Warnings)
	}

	// Without planner, Default stays nil (off).
	noPlan, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if noPlan.Human.MCP.Start.Default != nil {
		t.Fatalf("Start.Default without planner = %v, want nil", noPlan.Human.MCP.Start.Default)
	}
}

func TestStartExcept(t *testing.T) {
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	okDoc := maku + access + "  mcp:\n    enabled: true\n    start:\n      default: true\n      except: [Smana/a]\n"
	cfg, err := Load(write(t, okDoc))
	if err != nil {
		t.Fatalf("valid start block failed: %v", err)
	}
	if cfg.Human.MCP.Start.Default == nil || !*cfg.Human.MCP.Start.Default || len(cfg.Human.MCP.Start.Except) != 1 || cfg.Human.MCP.Start.Except[0] != "Smana/a" {
		t.Fatalf("Start = %+v", cfg.Human.MCP.Start)
	}

	for name, tc := range map[string]struct {
		doc, want string
	}{
		"not owner/name": {
			maku + access + "  mcp:\n    enabled: true\n    start:\n      except: [not-a-repo]\n",
			"owner/name",
		},
		"duplicate except": {
			maku + access + "  mcp:\n    enabled: true\n    start:\n      except: [Smana/a, smana/A]\n",
			"declared twice",
		},
		"without human.access": {
			maku + "  mcp:\n    enabled: true\n    start:\n      default: true\n",
			"human.mcp.start needs human.access",
		},
		"without mcp.enabled": {
			maku + access + "  mcp:\n    start:\n      default: true\n",
			"human.mcp.start needs human.mcp.enabled",
		},
		"local mode": {
			localConfig + "  mcp:\n    start:\n      default: true\n",
			"human.mcp.start: mode local",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, tc.doc)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSessionStartRefused(t *testing.T) {
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	const wantErr = "human.mcp.sessionStart was removed: use human.mcp.start"
	for name, doc := range map[string]string{
		"non-empty": maku + access + "  mcp:\n    enabled: true\n    sessionStart: [o/r]\n",
		"empty":     maku + access + "  mcp:\n    enabled: true\n    sessionStart: []\n",
		"local":     localConfig + "  mcp:\n    sessionStart: [o/r]\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, doc)); err == nil || !strings.Contains(err.Error(), wantErr) {
				t.Fatalf("got %v, want %q", err, wantErr)
			}
		})
	}
}
func TestLoadRoomActs(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Human.RoomActs, []string{"answer", "retry"}) {
		t.Fatalf("default roomActs = %v, want [answer retry]", c.Human.RoomActs)
	}
	c, err = Load(write(t, valid+"  roomActs: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Human.RoomActs == nil || len(c.Human.RoomActs) != 0 {
		t.Fatalf("explicit empty roomActs = %#v, want empty non-nil slice", c.Human.RoomActs)
	}
	c, err = Load(write(t, valid+"  roomActs: [answer, retry, split, plan, file, stop]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Human.RoomActs, KnownRoomActs) {
		t.Fatalf("all roomActs = %v, want %v", c.Human.RoomActs, KnownRoomActs)
	}
	for name, tc := range map[string]struct {
		doc, want string
	}{
		"unknown act":   {valid + "  roomActs: [answer, teleport]\n", "not one of"},
		"duplicate act": {valid + "  roomActs: [answer, answer]\n", "listed twice"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, tc.doc)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestIntakeWholePlansSwitch(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if !c.IntakeWholePlans() {
		t.Fatal("human.intake.wholePlans must default to true")
	}
	off, err := Load(write(t, valid+"  intake:\n    wholePlans: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if off.IntakeWholePlans() {
		t.Fatal("human.intake.wholePlans: false did not load")
	}
	on, err := Load(write(t, valid+"  intake:\n    wholePlans: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !on.IntakeWholePlans() {
		t.Fatal("human.intake.wholePlans: true did not load")
	}
}

func TestLoadLearning(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.Learning.Enabled {
		t.Fatal("learning.enabled must default to false")
	}
	on, err := Load(write(t, valid+"learning:\n  enabled: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !on.Learning.Enabled {
		t.Fatal("learning.enabled: true did not load")
	}
	for _, tc := range []struct{ name, body string }{
		{"unknown field", valid + "learning:\n  enable: true\n"},
		{"string bool", valid + "learning:\n  enabled: \"true\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(write(t, tc.body)); err == nil {
				t.Fatal("want strict decode error")
			}
		})
	}
}

func TestTracing(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil || c.Tracing.OTLPEndpoint != "" {
		t.Fatalf("unset: endpoint %q, err %v", c.Tracing.OTLPEndpoint, err)
	}
	c, err = Load(write(t, valid+"\ntracing:\n  otlpEndpoint: collector.observability.svc.cluster.local:4317\n"))
	if err != nil || c.Tracing.OTLPEndpoint != "collector.observability.svc.cluster.local:4317" {
		t.Fatalf("set: endpoint %q, err %v", c.Tracing.OTLPEndpoint, err)
	}
	for name, endpoint := range map[string]string{
		"a URL is not host:port": "http://collector.observability.svc:4318",
		"a host with no port":    "collector.observability.svc",
		"a path":                 "collector:4317/v1/traces",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, valid+"\ntracing:\n  otlpEndpoint: \""+endpoint+"\"\n"))
			if err == nil || !strings.Contains(err.Error(), "tracing.otlpEndpoint") {
				t.Fatalf("err %v, want tracing.otlpEndpoint refused", err)
			}
		})
	}
	if _, err := Load(write(t, valid+"\ntracing:\n  endpoint: collector:4317\n")); err == nil {
		t.Fatal("an unknown tracing key must fail the strict decode")
	}
}

func TestSkillRecommendationsConfig(t *testing.T) {
	base := func(block string) string {
		return strings.Replace(valid, "human:\n", "human:\n  skillRecommendations:\n"+block, 1)
	}
	for name, c := range map[string]struct {
		yaml    string
		wantErr string
		want    SkillRecommendationsConfig
	}{
		"defaults": {yaml: base("    url: http://gw/clients/recommender/v1\n    apiKeyFile: /k\n"),
			want: SkillRecommendationsConfig{URL: "http://gw/clients/recommender/v1", APIKeyFile: "/k", Model: "tier-standard", DailyPasses: 20}},
		"a key file is required with a url":        {yaml: base("    url: http://gw/v1\n"), wantErr: "skillRecommendations.apiKeyFile"},
		"a model outside C5's names":               {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    model: gpt-9\n"), wantErr: "skillRecommendations.model"},
		"a url with no scheme":                     {yaml: base("    url: gw/v1\n    apiKeyFile: /k\n"), wantErr: "skillRecommendations.url"},
		"a negative daily cap":                     {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    dailyPasses: -1\n"), wantErr: "skillRecommendations.dailyPasses"},
		"an unknown field fails startup":           {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    bogus: x\n"), wantErr: "bogus"},
		"an enabled internal route needs its pair": {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    internal: {enabled: true}\n"), wantErr: "skillRecommendations.internal"},
		"an internal url with a bad scheme":        {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    internal: {enabled: true, url: file:///etc/passwd, apiKeyFile: /k}\n"), wantErr: "skillRecommendations.internal.url"},
		"an internal url with no scheme":           {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    internal: {enabled: true, url: gw/v1, apiKeyFile: /k}\n"), wantErr: "skillRecommendations.internal.url"},
		"an internal url with no host":             {yaml: base("    url: http://gw/v1\n    apiKeyFile: /k\n    internal: {enabled: true, url: http:///v1, apiKeyFile: /k}\n"), wantErr: "skillRecommendations.internal.url"},
		"a valid internal route": {yaml: base("    url: http://gw/clients/recommender/v1\n    apiKeyFile: /k\n    internal: {enabled: true, url: https://gw/clients/recommender-internal/v1, apiKeyFile: /ik}\n"),
			want: SkillRecommendationsConfig{URL: "http://gw/clients/recommender/v1", APIKeyFile: "/k", Model: "tier-standard", DailyPasses: 20}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Load(write(t, c.yaml))
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, ok := cfg.SkillRecommendations()
			if !ok || got.URL != c.want.URL || got.Model != c.want.Model || got.DailyPasses != c.want.DailyPasses {
				t.Fatalf("got %#v", got)
			}
		})
	}
}

// human.projects.enabled is off unless a file turns it on, in either mode; a typo fails the load.
func TestLoadProjects(t *testing.T) {
	for _, tc := range []struct {
		name    string
		file    string
		want    bool
		refused bool
	}{
		{name: "absent", file: valid},
		{name: "on", file: valid + "  projects:\n    enabled: true\n", want: true},
		{name: "off", file: valid + "  projects:\n    enabled: false\n"},
		{name: "on in mode local", file: localConfig + "  projects:\n    enabled: true\n", want: true},
		{name: "a misspelt key", file: valid + "  projects:\n    enable: true\n", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(write(t, tc.file))
			if tc.refused {
				if err == nil {
					t.Fatal("an unknown key under human.projects loaded")
				}
				return
			}
			if err != nil || c.Human.Projects.Enabled != tc.want {
				t.Fatalf("enabled %v, err %v", c.Human.Projects.Enabled, err)
			}
		})
	}
}

func TestIssuerCAFileAndRoomToolsAuthJWKS(t *testing.T) {
	t.Run("caFile on jwks runIssuer is accepted", func(t *testing.T) {
		y := strings.Replace(valid,
			"    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n",
			"    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n    caFile: /etc/substrate/ca.crt\n", 1)
		c, err := Load(write(t, y))
		if err != nil {
			t.Fatal(err)
		}
		if c.RunIssuers[0].CAFile != "/etc/substrate/ca.crt" {
			t.Fatalf("caFile = %q", c.RunIssuers[0].CAFile)
		}
	})

	t.Run("relative caFile is refused", func(t *testing.T) {
		y := strings.Replace(valid,
			"    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n",
			"    jwksURL: https://oidc.eks.eu-west-3.amazonaws.com/id/X/keys\n    caFile: relative/ca.crt\n", 1)
		if _, err := Load(write(t, y)); err == nil || !strings.Contains(err.Error(), "caFile") {
			t.Fatalf("got %v, want caFile error", err)
		}
	})

	t.Run("caFile on tokenreview issuer is refused", func(t *testing.T) {
		y := `
publicURL: http://localhost:8080
runIssuers:
  - mode: tokenreview
    caFile: /etc/substrate/ca.crt
    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'
human:
  mode: local
`
		if _, err := Load(write(t, y)); err == nil || !strings.Contains(err.Error(), "caFile") {
			t.Fatalf("got %v, want caFile error", err)
		}
	})

	t.Run("roomTools.auth jwks with jwks runIssuer is accepted", func(t *testing.T) {
		c, err := Load(write(t, valid+"roomTools:\n  auth: jwks\n"))
		if err != nil {
			t.Fatal(err)
		}
		if c.RoomToolsAuth() != RoomToolsAuthJWKS {
			t.Fatalf("RoomToolsAuth() = %q", c.RoomToolsAuth())
		}
	})

	t.Run("roomTools.auth jwks with only tokenreview runIssuers is refused", func(t *testing.T) {
		y := `
publicURL: http://localhost:8080
runIssuers:
  - mode: tokenreview
    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'
roomTools:
  auth: jwks
human:
  mode: local
`
		if _, err := Load(write(t, y)); err == nil || !strings.Contains(err.Error(), "roomTools.auth: jwks") {
			t.Fatalf("got %v, want roomTools.auth jwks error", err)
		}
	})

	t.Run("substrate runs kind matches substrate subPattern", func(t *testing.T) {
		y := `
publicURL: http://localhost:8080
runs:
  subjectMode: substrate
runIssuers:
  - issuer: https://idp.ate-system.svc
    jwksURL: https://idp.ate-system.svc/.well-known/jwks.json
    caFile: /etc/substrate/ca.crt
    subPattern: '^actor/(?:maku-public|maku-internal)/run-([a-z2-7]{8})$'
roomTools:
  auth: jwks
human:
  mode: local
`
		c, err := Load(write(t, y))
		if err != nil {
			t.Fatal(err)
		}
		if c.Runs.EffectiveSubjectMode() != runwatch.SubjectModeSubstrate {
			t.Fatalf("subjectMode = %q", c.Runs.EffectiveSubjectMode())
		}
	})
}

func TestBridgeIssuerAndPrincipals(t *testing.T) {
	noSys := `
publicURL: http://localhost:8080
runIssuers:
  - mode: tokenreview
    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'
human:
  mode: local
`
	cases := map[string]struct {
		yaml    string
		wantErr string
	}{
		"bridgePrincipals falling back to systemIssuer": {
			yaml: valid + "bridgePrincipals:\n  system:serviceaccount:agent-system:maku-bridge: system:bridge\n",
		},
		"bridgePrincipals with dedicated bridgeIssuer (jwks + caFile)": {
			yaml: noSys + "bridgeIssuer:\n  issuer: https://k8s.example\n  jwksURL: https://k8s.example/jwks\n  caFile: /etc/ca.crt\nbridgePrincipals:\n  system:serviceaccount:agent-system:maku-bridge: system:bridge\n",
		},
		"bridgePrincipals with dedicated bridgeIssuer (tokenreview)": {
			yaml: noSys + "bridgeIssuer:\n  mode: tokenreview\nbridgePrincipals:\n  system:serviceaccount:agent-system:maku-bridge: system:bridge\n",
		},
		"bridgePrincipals without bridgeIssuer or systemIssuer": {
			yaml:    noSys + "bridgePrincipals:\n  system:serviceaccount:agent-system:maku-bridge: system:bridge\n",
			wantErr: "bridgePrincipals: needs bridgeIssuer or systemIssuer",
		},
		"bridgePrincipals value without system prefix": {
			yaml:    valid + "bridgePrincipals:\n  system:serviceaccount:agent-system:maku-bridge: bridge\n",
			wantErr: "must be system:<component>",
		},
		"bridgePrincipals value bare system:": {
			yaml:    valid + "bridgePrincipals:\n  system:serviceaccount:agent-system:maku-bridge: 'system:'\n",
			wantErr: "must be system:<component>",
		},
		"bridgeIssuer with subPattern refused": {
			yaml:    noSys + "bridgeIssuer:\n  issuer: https://k8s.example\n  jwksURL: https://k8s.example/jwks\n  subPattern: '^run-([a-z2-7]{8})$'\n",
			wantErr: "bridgeIssuer: subPattern",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, tc.yaml))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
