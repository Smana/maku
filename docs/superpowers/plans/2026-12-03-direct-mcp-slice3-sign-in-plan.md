# Direct MCP, slice 3: spike, then sign-in. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A coding agent given the broker's URL and one client ID signs in through the browser and lists the broker's tools with no `maku` binary, while no token of that client can approve a merge, a push or a spend.

**Architecture:** A setting `human.mcp.direct` names a second client ID (`maku-mcp`) that `authn.Humans` accepts as a bearer beside `maku`'s. With the setting on, the broker serves RFC 9728 protected-resource metadata, answers an unauthenticated `/mcp` with a `401` challenge, drops every forwarded identity header on `/mcp`, and wraps each approval route in a refusal for that client. The umbrella chart adds a second HTTPRoute rule (and Ingress paths) that sends `/mcp` and the metadata paths straight to the broker, and a policy that admits the gateway on `:8080`.

**Tech Stack:** Go 1.27 (stdlib `testing`, `httptest`, `go/parser`), `golang-jwt/jwt/v5` (already used by `internal/authn`), Helm with yq/jq render tests, TypeScript + vitest + esbuild, Hugo docs checked by `hack/docs.sh`.

**Spec:** `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`, sections "Spike before slice 3", "Sign-in (D6, D11)", the D5 enforcement bullet of "Tool surface", "Security invariants". Decisions D1–D14 are fixed.

## Global Constraints

- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- `task check` exits 0 at the end (Docker running for the store tests). Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- No `fmt.Print*`, `log.*`, `slog.Default()` in library code: log through `s.log()`. No `time.Sleep` outside tests. No `http.DefaultClient`.
- Strict config: unknown keys fail `config.Load`; a new key is added to the struct, to `Validate` and to the chart schema together.
- Secrets and ids are read from mounted files at use (`idFile`), never from flags.
- The setting `human.mcp.direct.enabled` defaults to `false`. Off, the metadata path answers 404 and `/mcp` behaves as today (spec, "Testing and acceptance").
- `hack/names.sh` refuses the bare word `roomctl` in new text except in the legacy spellings it lists (`RoomctlClient`, `roomctlClientIDFile`, `/api/roomctl`, `ViaRoomctl`): reuse those identifiers, coin no new one.
- Docs pass `task docs`: no design id (`D5`, `D11`), no cluster name, no status word ("planned", "not built") in reader pages.
- The committed UI bundle is rebuilt with `task ui:build` after any `web/src` change and committed.
- Never run a command with `HOME=...` or `env -i`.
- Commits are conventional, in English, with no trailers. Work in a git worktree branched from `origin/main`.

---

## Depends on (verify before Task 1)

Slices 1 and 2 are assumed merged. This plan relies on little of them; check each line and stop if one fails.

| From | What this plan relies on | Verify |
|---|---|---|
| Slice 2 | `internal/humanapi/mcp.go` still has the client check that answers `403 mcp_needs_maku` (`reasonMCPClient`), inside `func (s *Server) mcp`, after `s.principal(w, r)` | `grep -n 'reasonMCPClient' internal/humanapi/mcp.go` prints the constant and one use in `mcp` |
| Slice 2 | `/mcp` serves `server/discover` for 2026-07-28, so a client that has signed in can list tools on either generation | `grep -rn '"server/discover"' internal/humanapi internal/mcpwire` prints at least one line |
| Slice 1 | Nothing new is counted here except `rooms_rejected_actions_total{reason}` through `s.rejected`, which predates it | `grep -n 'func (s \*Server) rejected' internal/humanapi/server.go` |
| Slice 1 | If slice 1 wraps the `http.ResponseWriter` of `/mcp` (a status recorder for spans), the wrapper has `Unwrap() http.ResponseWriter` | `grep -n 'Unwrap() http.ResponseWriter' internal/humanapi/*.go`; none is fine when `mcp` receives the plain writer |

Line numbers below were read on `ec4c8cdd` (before slices 1 and 2). Locate every anchor by the quoted text, not by its number.

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| How `human.mcp.enabled` is defined | `MCPConfig` in `internal/config/config.go:627-643`, field `MCP MCPConfig` on `HumanConfig` (`:110-112`). Validation in `HumanConfig`'s validate: `human.mcp.enabled: needs human.roomctlClientIDFile` (`:1442-1443`), mode local refuses it (`:1403-1405`). Tests: `internal/config/mcp_test.go`. |
| How it reaches the server | `internal/app/broker.go:583` (`MCP: h.MCP.Enabled`), client ids through `idFile(path) func() string` (`internal/app/jwks.go:214`), read on every call. `internal/app/seams.go:22` lists the mounted id files the start-up check reads. |
| How the chart mirrors it | `charts/maku/templates/_helpers.tpl:469-510` (`ap.human`) copies `broker.human` verbatim, so `mcp.direct` needs no template line. Id files are filled from `broker.oidc.keys` (`:476-482`); `charts/maku/values.schema.json:155-171` has `additionalProperties: false` on `oidc.keys`. |
| Who checks the client of a bearer | `authn.Humans.Authenticate` (`internal/authn/humans.go:227-273`): a bearer whose access-token client is the CLI's (`h.maku()`) is a `maku` principal; anything else must be a web session. `Humans.clients()` (`:88`) is the allow-list. `authenticateID` (`:285`) is token use `id`. |
| Where forwarded identity headers are read | One place: `authn.ForwardedAccessHeader` (`X-Forwarded-Access-Token`), `internal/authn/humans.go:260` and `:293`. No Go code reads `X-Forwarded-User` or `X-Auth-Request-*`. The web route already removes 13 identity headers at the gateway (`afumbrella.identityHeaders`, `charts/agent-factory/templates/_helpers.tpl:514-528`). |
| How identity clients are declared | No chart template creates an IdP client. Ids arrive in the Secret `broker.oidc.existingSecret` (keys `web-client-id`, `cli-client-id`, `project-id`), listed for the install wizard in `internal/install/secrets.go:121-125`. The k3d legs use the stub IdP `hack/e2e-stub`, which accepts any `client_id`. |
| The route today | `charts/agent-factory/templates/expose.yaml`: one HTTPRoute `rooms-web`, one rule `PathPrefix /` to `rooms-web-proxy:80`. `charts/agent-factory/tests/render.sh:863` pins `(.spec.rules | length) == 1`. The broker's NetworkPolicy and CiliumNetworkPolicy admit `:8080` from `rooms-web-proxy` alone (`charts/maku/templates/broker-netpol.yaml:55-63`, `broker-cnp.yaml:52-62`; asserted by `charts/agent-factory/tests/expose.sh:136,144`). |
| oauth2-proxy and the new client | `OAUTH2_PROXY_EXTRA_JWT_ISSUERS` names the CLI client only (`charts/agent-factory/templates/web-proxy.yaml:88-89`). This plan leaves it so: a `maku-mcp` bearer on any proxied path is not passed through, which is one more fence in front of the approval routes. |
| Where the web UI shows setup commands | `web/src/view.ts`: `setupSteps` (`:775-793`) and `cliSetup` (`:853-890`), fed by `GET /api/roomctl` (`writeSetup`, `internal/humanapi/rooms.go:176-205`). Tests: `web/test/cli-setup.test.ts`. |

## Approval routes (the D5 list)

Every route of `internal/humanapi` that records an approval of a merge, a push or a spend. Task 7 wraps each and its test enumerates them.

| Route | Handler | What it approves | Today's fence |
|---|---|---|---|
| `GET /v1/ws`, act frame `decide` | `viewer.act` → `Actor.decide` | a run's pending approval (`forge.push` among them) | `policy.Decide` needs the web UI's standing |
| `POST /api/approval-memory/grants` | `createGrant` | a saved approval grant | `grantWriter`: `web_only` |
| `POST /api/approval-memory/grants/{id}/{action}` | `moveGrant` | suspends or restores a grant | `grantWriter` |
| `POST /api/policy/promotions` | `requestPromotion` | asks for a merge policy to go live | `policyPromotionWriter` **admits a CLI bearer** |
| `POST /api/policy/promotions/{id}` | `movePromotion` | approves or refuses the promotion | `policyWriter`: `web_only` |
| `POST /api/policy/exceptions` | `requestException` | asks for a merge exception | `policyWriter` |
| `POST /api/policy/exceptions/{id}` | `decideException` | decides it | `policyWriter` |
| `POST /api/coordinations/{task}/confirmations` | `coordinationConfirmRoute` | confirms a parent's plan and its budget | web client only |
| `POST /api/slack/decisions` (`slackDecidePath`) | `slackDecide` | a push approval from Slack | sponsored bearer only |
| `POST /api/chat/decisions` (`chatDecidePath`) | `chatActRoute(ChatDecide)` | the same, through the chat routes | sponsored bearer and proof |

Not approvals, and left unwrapped: starts (`POST /api/handoffs/{id}/start`, `POST /api/rooms`, routine runs), task acts (`answer`, `retry`, `stop`, `plan`, `split`, `steer`, `amend`), lessons, links, previews, drills and backtests. Task 7's test holds this classification: a new mutating route fails it until someone classifies it.

## Deviations from the spec

1. **"The charts add the `maku-mcp` public client" becomes "the charts carry its id".** No chart in this repository creates an IdP client (see the table above); the web and CLI clients are created by the operator and their ids mounted from a Secret. The chart gains the key `broker.oidc.keys.mcp` and the docs say how to create the client (public, authorization code with PKCE, loopback redirect URIs, JWT access tokens). Closest faithful alternative; the ZITADEL composition that creates clients lives in the host repository.
2. **`human.mcp.direct.enabled` needs token use `access`.** An MCP client presents its access token, never an ID token, so `preset: generic` with `tokenUse: id` is refused at load with the reason. The spec does not say; without it the setting would read as on and refuse every sign-in.
3. **Forwarded headers are stripped on `/mcp` only while the setting is on.** The spec asks that none is read "on the bypassed path"; off, `/mcp` "behaves as today".

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md` | Modify | the spike's answers |
| `internal/config/config.go` | Modify | `MCPDirect`, its validation |
| `internal/config/mcp_test.go` | Modify | `TestLoadMCPDirect` |
| `internal/authn/humans.go` | Modify | `HumanOptions.MCP`, the second bearer client |
| `internal/authn/humans_test.go` | Modify | `TestHumansMCPClient`, `TestHumansMCPClientIgnoresForwardedHeaders` |
| `internal/app/jwks.go`, `internal/app/broker.go`, `internal/app/seams.go` | Modify | wiring of the id file |
| `internal/humanapi/mcpdirect.go` | Create | `MCPDirect` helpers: client check, metadata handlers, challenge, header strip, `noMCPApproval` |
| `internal/humanapi/mcpdirect_test.go` | Create | their tests |
| `internal/humanapi/approvalroutes_test.go` | Create | the route classification and the call of every approval route |
| `internal/humanapi/server.go`, `mcp.go`, `ws.go`, `grants.go`, `policy.go`, `chatacts.go`, `rooms.go` | Modify | fields, routes, wrappers, setup answer |
| `charts/maku/templates/_helpers.tpl`, `values.yaml`, `values.schema.json`, `tests/render.sh`, `README.md` | Modify | `broker.oidc.keys.mcp` |
| `internal/install/secrets.go` | Modify | the Secret's fourth key |
| `charts/agent-factory/templates/expose.yaml`, `_helpers.tpl` | Modify | the direct rule and paths |
| `charts/agent-factory/templates/mcp-direct-netpol.yaml` | Create | the gateway's way to `:8080` |
| `charts/agent-factory/tests/render.sh`, `tests/expose.sh`, `values.yaml` | Modify | assertions, comments |
| `web/src/view.ts`, `web/test/cli-setup.test.ts`, `internal/humanapi/ui/dist/**` | Modify / rebuild | the per-agent command |
| `website/content/docs/{use/cli.md,install/identity.md,install/exposure.md,reference/config.md,reference/api.md}` | Modify | reader docs |

---

## Task 1: The spike (human-supervised, on a laptop)

No product code. An agent runs the commands; a human watches the browser steps and reads the answers. Everything is written under a temporary directory outside the repository, except the spec edit at the end.

**Files:**
- Modify: `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md` (new subsection after "### Spike before slice 3")
- Create (not committed): `$SPIKE/main.go`, `$SPIKE/opencode.jsonc`

**Needs:** Claude Code ≥ 2.1.231 (`claude --version`; 2.1.229 sends `127.0.0.1` instead of `localhost` in the redirect URI), OpenCode (`opencode --version`), Go, and an OIDC issuer you can add a client to: the team's ZITADEL, or Dex from `hack/oidc-probe/dex.yaml` with one more `staticClients` entry (`id: maku-mcp-spike`, `public: true`, `redirectURIs: [http://localhost:8976/callback, http://127.0.0.1:8976/callback]`). In ZITADEL: a Native application, authorization code with PKCE, auth method None, access token type JWT, the same two redirect URIs.

- [ ] **Step 1: Write the logging stub.** It plays a protected MCP server that offers both task shapes and logs what each client sends. It never prints a token: only a bearer's decoded claims.

```bash
SPIKE=$(mktemp -d) && cd "$SPIKE" && go mod init spike >/dev/null
export SPIKE_ISSUER=https://auth.example            # the issuer you registered the client with
export SPIKE_CLIENT_ID=maku-mcp-spike               # its client id
export SPIKE_SCOPES="openid profile email offline_access"   # ZITADEL: add urn:zitadel:iam:org:project:id:<project id>:aud
```

`$SPIKE/main.go`:

```go
package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
)

const self = "http://127.0.0.1:8765"

func claims(bearer string) string {
	parts := strings.Split(bearer, ".")
	if len(parts) != 3 {
		return "opaque token (not a JWT)"
	}
	b, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c map[string]any
	_ = json.Unmarshal(b, &c)
	keep := map[string]any{}
	for _, k := range []string{"iss", "aud", "azp", "client_id", "scope", "exp"} {
		keep[k] = c[k]
	}
	out, _ := json.Marshal(keep)
	return string(out)
}

func main() {
	meta := map[string]any{"resource": self + "/mcp", "authorization_servers": []string{os.Getenv("SPIKE_ISSUER")},
		"scopes_supported": strings.Fields(os.Getenv("SPIKE_SCOPES")), "bearer_methods_supported": []string{"header"}}
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		http.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			log.Printf("METADATA %s %s", r.Method, r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(meta)
		})
	}
	http.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		auth := r.Header.Get("Authorization")
		for _, h := range []string{"Mcp-Protocol-Version", "Mcp-Method", "Mcp-Name", "User-Agent"} {
			log.Printf("HEADER %s: %s", h, r.Header.Get(h))
		}
		log.Printf("REQUEST %s %s", r.Method, body)
		if os.Getenv("SPIKE_OPEN") == "" && !strings.HasPrefix(auth, "Bearer ") {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/mcp", scope="%s"`, self, os.Getenv("SPIKE_SCOPES")))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if auth != "" {
			log.Printf("BEARER claims %s", claims(strings.TrimPrefix(auth, "Bearer ")))
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Task json.RawMessage           `json:"task"`
				Meta map[string]json.RawMessage `json:"_meta"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		stateless := len(req.Params.Meta["io.modelcontextprotocol/protocolVersion"]) > 0
		tasksCap := map[string]any{"requests": map[string]any{"tools": map[string]any{"call": map[string]any{}}}}
		var res any
		switch req.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-11-25", "serverInfo": map[string]string{"name": "spike", "version": "0"},
				"capabilities": map[string]any{"tools": map[string]any{}, "tasks": tasksCap}}
		case "server/discover":
			res = map[string]any{"resultType": "complete", "supportedVersions": []string{"2025-11-25", "2026-07-28"},
				"serverInfo": map[string]string{"name": "spike", "version": "0"}, "ttlMs": 60000, "cacheScope": "private",
				"capabilities": map[string]any{"tools": map[string]any{}, "extensions": map[string]any{"io.modelcontextprotocol/tasks": map[string]any{}}}}
		case "tools/list":
			res = map[string]any{"resultType": "complete", "ttlMs": 60000, "cacheScope": "private", "tools": []any{map[string]any{"name": "spike_wait",
				"description": "Waits. Call it when asked to test the spike.", "inputSchema": map[string]any{"type": "object"},
				"execution": map[string]string{"taskSupport": "optional"}}}}
		case "tools/call":
			log.Printf("ANSWER tools/call: task param present=%v, stateless=%v, clientCapabilities=%s",
				len(req.Params.Task) > 0, stateless, req.Params.Meta["io.modelcontextprotocol/clientCapabilities"])
			res = map[string]any{"resultType": "complete", "content": []any{map[string]string{"type": "text", "text": "spike done"}}}
		default:
			res = map[string]any{"resultType": "complete"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8765", nil))
}
```

Run it in one terminal: `cd "$SPIKE" && go run . 2>&1 | tee spike.log`.

- [ ] **Step 2: Question 1, Claude Code.** Candidate command (syntax read on <https://code.claude.com/docs/en/mcp>, 2026-12-03: `--client-id` alone for a public client, `--callback-port` to match the registered redirect URI `http://localhost:PORT/callback`):

```bash
claude mcp add --transport http --client-id "$SPIKE_CLIENT_ID" --callback-port 8976 maku-spike http://127.0.0.1:8765/mcp
claude mcp login maku-spike          # opens the browser; the human signs in
claude mcp list                      # maku-spike must read as connected
```

If the sign-in asks for scopes the issuer refuses, or the token lacks the audience, remove and add again with the scopes pinned:

```bash
claude mcp remove maku-spike
claude mcp add-json maku-spike "{\"type\":\"http\",\"url\":\"http://127.0.0.1:8765/mcp\",\"oauth\":{\"clientId\":\"$SPIKE_CLIENT_ID\",\"callbackPort\":8976,\"scopes\":\"$SPIKE_SCOPES\"}}"
claude mcp login maku-spike
```

Read in `spike.log`: a `METADATA` line (the client fetched the protected-resource metadata), then a `BEARER claims` line. Record the exact command that worked, the redirect URI the issuer saw, and the claims (`aud`, `client_id` or `azp`, `scope`). An "opaque token" line means the client was not created with JWT access tokens: fix the client, not the plan.

- [ ] **Step 3: Question 1, OpenCode.** Candidate config (field names read on <https://opencode.ai/docs/mcp-servers/>, 2026-12-03: snake case under `mcp.servers.<name>.oauth`, `client_secret` omitted for a public client). Write `$SPIKE/opencode.jsonc`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "maku-spike": {
        "type": "remote",
        "url": "http://127.0.0.1:8765/mcp",
        "oauth": {
          "client_id": "{env:SPIKE_CLIENT_ID}",
          "scope": "{env:SPIKE_SCOPES}",
          "callback_port": 8976,
          "redirect_uri": "http://127.0.0.1:8976/callback"
        }
      }
    }
  }
}
```

```bash
cd "$SPIKE" && opencode mcp auth maku-spike && opencode mcp list
```

Record the same three things. If OpenCode refuses `{env:...}` inside `scope`, write the literal string.

- [ ] **Step 4: Question 2, which tasks shape Claude Code speaks.** With the stub still running and Claude Code signed in:

```bash
cd "$SPIKE" && claude -p "Call the spike_wait tool of the maku-spike server once, then say done." --allowedTools "mcp__maku-spike__spike_wait"
grep -E 'REQUEST|ANSWER|HEADER Mcp-' spike.log | tail -40
```

Read: whether the first request is `initialize` (2025-11-25) or `server/discover` / a request with `_meta` (2026-07-28); on `tools/call`, whether a `task` param is present (the 2025-11-25 shape Maku has) or `clientCapabilities` holds `extensions["io.modelcontextprotocol/tasks"]` (the 2026-07-28 extension); and whether `elicitation` is `{form, url}`. Repeat with `opencode run "Call the spike_wait tool once"` and record that it declares no tasks.

- [ ] **Step 5: Question 3, forwarded identity headers.** First in the code, then against a broker.

```bash
cd <the maku worktree>
grep -rn 'X-Forwarded\|X-Auth-Request\|ForwardedAccessHeader' internal cmd --include=*.go | grep -v _test.go
```

Expected today: `internal/authn/humans.go` only (`ForwardedAccessHeader`, read in `Authenticate` and `authenticateID`). Then, on any OIDC install you can port-forward (the k3d identity leg, `task chart:identity:k3d`, leaves one up), with a `maku` token (`maku login`, then the token `maku` stores; never paste it into a prompt or a log):

```bash
kubectl -n <namespace> port-forward svc/room-broker 18080:8080 &
call() { curl -s -o /dev/null -w '%{http_code}\n' -X POST http://127.0.0.1:18080/mcp -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' "$@" -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'; }
call
for h in X-Forwarded-User X-Forwarded-Email X-Forwarded-Groups X-Forwarded-Preferred-Username X-Forwarded-Access-Token \
         X-Auth-Request-User X-Auth-Request-Email X-Auth-Request-Groups X-Auth-Request-Preferred-Username X-Auth-Request-Access-Token; do
  printf '%s: ' "$h"; call -H "$h: agents-admin"
done
```

Expected: `200` on every line, the same as without a header. Any other status, or a different tool list, is a "yes". Note the one known reader: with a *web* ID token as the bearer, a caller-chosen `X-Forwarded-Access-Token` turns a `401` into a web principal, which `/mcp` then refuses with `403`. That is why Task 6 strips the header whatever this step finds.

- [ ] **Step 6: Record the answers in the spec.** Insert after the paragraph that ends "slice 3 strips or refuses those headers on `/mcp` before anything else ships.":

```markdown
#### Spike results (<date>)

| # | Question | Answer |
|---|---|---|
| 1a | Claude Code, pre-registered client | <yes/no>. Command: `<the command that worked>`. Redirect URI sent: `<uri>`. Token: `aud` <…>, client in `<client_id|azp>`, scopes `<…>`. Version <…>. |
| 1b | OpenCode, pre-registered client | <yes/no>. Config: `<the oauth block that worked>`. Redirect URI sent: `<uri>`. Token: <…>. Version <…>. |
| 2 | Tasks shape Claude Code speaks to a server offering both | <2025-11-25 `task` param / 2026-07-28 extension>. Elicitation declared: <…>. OpenCode: <…>. |
| 3 | Forwarded identity header reaching a trusting handler | <no / yes: which header, which handler>. Slice 3 strips the ten headers on `/mcp` either way. |
```

Fill every `<…>` from the log; this table is the one place in this plan where the content comes from the run. Also correct "Facts this design rests on" where an answer contradicts it.

- [ ] **Step 7: Decide and commit.**

| Answer | What changes below |
|---|---|
| 1a or 1b is "no" | That client stays on the relay: Task 9 leaves its command out. Nothing else changes. |
| The redirect URI is `127.0.0.1` for one client and `localhost` for the other | Task 10's identity page lists both loopback forms (it already does). |
| A token's client is in `azp`, not `client_id` | Nothing: `Claims.issuedTo` reads both under preset generic; under preset zitadel the access token carries `client_id`. |
| 3 is "yes" for a header outside Task 6's list | Add it to `mcpForwardedHeaders` in Task 6 and to the chart's `afumbrella.identityHeaders`. |

```bash
git add docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md
git commit -m "docs(specs): record the direct MCP spike's answers"
```

Clean up: `claude mcp remove maku-spike`, `opencode mcp logout maku-spike`, delete `$SPIKE`, remove the spike client from the issuer.

---

## Task 2: The setting `human.mcp.direct`

**Files:**
- Modify: `internal/config/config.go` (`MCPConfig`, after the `Start MCPStart` field; the human validation beside `human.mcp.enabled: needs human.roomctlClientIDFile`; the mode-local block beside `human.mcp.enabled: mode local serves no /mcp`)
- Test: `internal/config/mcp_test.go` (append)

**Interfaces:**
- Produces: `type MCPDirect struct { Enabled bool; ClientIDFile string }`, field `MCPConfig.Direct MCPDirect` (`json:"direct,omitzero"`).

- [ ] **Step 1: Write the failing test.** Append to `internal/config/mcp_test.go`:

```go
// The direct connection (no maku binary) is its own switch under human.mcp, off by default: on, it
// names the second client /mcp accepts, and it needs what a bearer-only sign-in needs.
func TestLoadMCPDirect(t *testing.T) {
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	on := "  mcp:\n    enabled: true\n    direct:\n      enabled: true\n      clientIDFile: /etc/room-broker/oidc/mcp-client-id\n"
	c, err := Load(write(t, maku+"  mcp:\n    enabled: true\n"))
	if err != nil || c.Human.MCP.Direct.Enabled {
		t.Fatalf("off by default: %+v, %v", c.Human.MCP.Direct, err)
	}
	c, err = Load(write(t, maku+on))
	if err != nil || !c.Human.MCP.Direct.Enabled || c.Human.MCP.Direct.ClientIDFile != "/etc/room-broker/oidc/mcp-client-id" {
		t.Fatalf("on: %+v, %v", c.Human.MCP.Direct, err)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"without /mcp":          {maku + "  mcp:\n    direct:\n      enabled: true\n      clientIDFile: /x\n", "human.mcp.direct.enabled needs human.mcp.enabled"},
		"without its client id": {maku + "  mcp:\n    enabled: true\n    direct:\n      enabled: true\n", "human.mcp.direct.clientIDFile is required"},
		"the CLI's id file again": {maku + "  mcp:\n    enabled: true\n    direct:\n      enabled: true\n      clientIDFile: /etc/room-broker/roomctl/client-id\n",
			"human.mcp.direct.clientIDFile must differ from human.roomctlClientIDFile and human.clientIDFile"},
		"a client id file while off": {maku + "  mcp:\n    enabled: true\n    direct:\n      clientIDFile: /x\n", "human.mcp.direct.clientIDFile needs human.mcp.direct.enabled"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}
```

Two more cases need fixtures this file does not have. Find the generic-preset fixture and the local-mode fixture the package's tests already use (`grep -n 'preset: generic' internal/config/*_test.go | head -3`, `grep -n 'mode: local' internal/config/*_test.go | head -3`) and add, in the same test, one `Load` of each with the `on` block appended, expecting `human.mcp.direct.enabled needs tokenUse access: an MCP client presents its access token` (generic preset with `tokenUse: id`) and `human.mcp.direct: mode local takes no direct connection` (mode local).

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/config -run TestLoadMCPDirect -race -count=1
```

Expected: a load error, `unknown field "direct"` (the strict decoder), on the first `Load` that carries the block.

- [ ] **Step 3: Implement.** In `MCPConfig`, after `Start MCPStart`:

```go
	// Direct is the direct connection (no maku binary): a second client whose bearers /mcp accepts,
	// the OAuth protected-resource metadata and the 401 challenge. Off by default.
	Direct MCPDirect `json:"direct,omitzero"`
```

After the `MCPStart` type:

```go
// MCPDirect is human.mcp.direct: a coding agent signs in with the public client whose id
// ClientIDFile holds (authorization code with PKCE) and calls /mcp with its access token.
type MCPDirect struct {
	Enabled bool `json:"enabled,omitempty"`
	// ClientIDFile is a mounted file holding that client's id, read at use like the other id files.
	ClientIDFile string `json:"clientIDFile,omitempty"`
}
```

In the human validation, directly after the `human.mcp.enabled: needs human.roomctlClientIDFile` check:

```go
	switch d := h.MCP.Direct; {
	case !d.Enabled && d.ClientIDFile != "":
		errs = append(errs, errors.New("human.mcp.direct.clientIDFile needs human.mcp.direct.enabled"))
	case !d.Enabled:
	case !h.MCP.Enabled:
		errs = append(errs, errors.New("human.mcp.direct.enabled needs human.mcp.enabled: it is a second way in to /mcp"))
	case d.ClientIDFile == "":
		errs = append(errs, errors.New("human.mcp.direct.clientIDFile is required: /mcp accepts that client's tokens beside maku's"))
	case d.ClientIDFile == h.RoomctlClientIDFile || d.ClientIDFile == h.ClientIDFile:
		errs = append(errs, errors.New("human.mcp.direct.clientIDFile must differ from human.roomctlClientIDFile and human.clientIDFile: the client is its own"))
	case h.EffectiveTokenUse() != TokenUseAccess:
		errs = append(errs, errors.New("human.mcp.direct.enabled needs tokenUse access: an MCP client presents its access token, never an ID token"))
	}
```

`EffectiveTokenUse` and `TokenUseAccess` exist in this package (`grep -n 'func (h HumanConfig) EffectiveTokenUse\|TokenUseAccess *=' internal/config/config.go`). In the mode-local block, after the `human.mcp.enabled: mode local serves no /mcp` check:

```go
		if h.MCP.Direct.Enabled || h.MCP.Direct.ClientIDFile != "" {
			errs = append(errs, errors.New("human.mcp.direct: mode local takes no direct connection: there is no IdP to sign in to"))
		}
```

The mode-local block returns before the OIDC checks; confirm it (`grep -n 'mode local' internal/config/config.go`), so the two never double-report.

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/config -race -count=1
```

Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/config/config.go internal/config/mcp_test.go
git commit -m "feat(config): add human.mcp.direct, the direct MCP connection's switch"
```

---

## Task 3: A second accepted bearer client in `authn.Humans`

**Files:**
- Modify: `internal/authn/humans.go` (`HumanOptions`, `Humans`, `NewHumansWith`, `clients`, `Authenticate`, `authenticateID`)
- Modify: `internal/app/jwks.go` (the `authn.NewHumansWith` call and the sponsored `Exclude`), `internal/app/seams.go` (`checkBrokerSecrets`)
- Test: `internal/authn/humans_test.go` (append)

**Interfaces:**
- Consumes: `config.MCPDirect` (Task 2).
- Produces: `HumanOptions.MCP func() string`. A bearer whose access-token client is that id authenticates as `Principal{ClientID: <that id>}`. Never as a web session, never under token use `id`.

- [ ] **Step 1: Write the failing test.** Append to `internal/authn/humans_test.go`:

```go
const mcpClient = "maku-mcp-client"

func (s signer) humansWithMCP() *Humans {
	return NewHumansWith(s.verifier(), HumanOptions{TokenUse: TokenUseAccess, ZITADEL: true, Audience: func() string { return project },
		Web: func() string { return webClient }, CLI: func() string { return cliClient }, MCP: func() string { return mcpClient }, Origin: uiOrigin})
}

// The direct connection's client is a second bearer client: its access token authenticates, as itself,
// and nothing else about who is admitted moves.
func TestHumansMCPClient(t *testing.T) {
	s := newSigner(t)
	h := s.humansWithMCP()
	aud := []string{mcpClient, project}
	for name, tc := range map[string]struct {
		humans  *Humans
		token   string
		wantErr error
		client  string
	}{
		"its access token":                {h, s.accessToken(t, "2918", aud, mcpClient, []string{"agents-member"}, time.Hour), nil, mcpClient},
		"maku's access token, as before":  {h, s.accessToken(t, "2918", []string{cliClient, project}, cliClient, nil, time.Hour), nil, cliClient},
		"a token for another resource":    {h, s.accessToken(t, "2918", []string{mcpClient, "another-project"}, mcpClient, nil, time.Hour), ErrUnauthenticated, ""},
		"another app of the project":      {h, s.accessToken(t, "2918", []string{"other-app", project}, "other-app", nil, time.Hour), ErrUnauthenticated, ""},
		"its token before it is declared": {s.humans(project, cliClient), s.accessToken(t, "2918", aud, mcpClient, nil, time.Hour), ErrUnauthenticated, ""},
		"its ID token is no credential":   {h, s.humanToken(t, "2918", aud, mcpClient, nil, time.Hour), ErrUnauthenticated, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := tc.humans.Authenticate(request(t, tc.token))
			if tc.wantErr == nil {
				if err != nil || p.ClientID != tc.client || p.ID != "human:2918" {
					t.Fatalf("principal %+v, err %v", p, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("admitted as %+v", p)
			}
		})
	}
	same := NewHumansWith(s.verifier(), HumanOptions{TokenUse: TokenUseAccess, ZITADEL: true, Audience: func() string { return project },
		Web: func() string { return webClient }, MCP: func() string { return webClient }, Origin: uiOrigin})
	if p, err := same.Authenticate(request(t, s.accessToken(t, "2918", []string{webClient, project}, webClient, nil, time.Hour))); err == nil {
		t.Fatalf("an MCP client id equal to the web client's made a bearer a principal: %+v", p)
	}
}

// Security invariant: on a bearer of the MCP client, no forwarded identity header has any effect.
func TestHumansMCPClientIgnoresForwardedHeaders(t *testing.T) {
	s := newSigner(t)
	h := s.humansWithMCP()
	token := s.accessToken(t, "2918", []string{mcpClient, project}, mcpClient, []string{"agents-member"}, time.Hour)
	want, err := h.Authenticate(request(t, token))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"X-Forwarded-Access-Token", "X-Forwarded-User", "X-Forwarded-Email", "X-Forwarded-Groups",
		"X-Forwarded-Preferred-Username", "X-Auth-Request-User", "X-Auth-Request-Email", "X-Auth-Request-Groups",
		"X-Auth-Request-Preferred-Username", "X-Auth-Request-Access-Token"} {
		t.Run(name, func(t *testing.T) {
			r := request(t, token)
			r.Header.Set(name, "agents-admin")
			got, err := h.Authenticate(r)
			if err != nil || got.ID != want.ID || got.ClientID != want.ClientID || !slices.Equal(got.Groups, want.Groups) {
				t.Fatalf("with %s: %+v, %v; want %+v", name, got, err, want)
			}
		})
	}
}
```

`request(t, token)` is `internal/authn/authn_test.go:70`; it sets `Authorization: Bearer`. The "ID token is no credential" case holds because an ID token of the MCP client has no distinct access token beside it; if it fails for another reason, read the returned error before touching the code.

- [ ] **Step 2: Run and see it fail.**

```bash
go test ./internal/authn -run 'TestHumansMCPClient' -race -count=1
```

Expected: build failure, `unknown field MCP in struct literal of type HumanOptions`.

- [ ] **Step 3: Implement.** In `HumanOptions`, replace the `Web, CLI func() string` field and its comment with:

```go
	// Web and CLI are the rooms clients: oauth2-proxy's, and maku's ("" until it has one). MCP is the
	// direct connection's public client (human.mcp.direct), nil or "" while it is off: a bearer
	// client like CLI, and never a web session.
	Web, CLI, MCP func() string
```

In `Humans`, after `maku     func() string // "" until phase 6`, add `mcp      func() string // "" while human.mcp.direct is off`. In `NewHumansWith`, set `mcp: o.MCP` in the literal and add `&h.mcp` to the loop that defaults nil functions to `none`. Replace `clients`:

```go
// clients is the rooms clients' ids that are set.
func (h *Humans) clients() []string {
	return slices.DeleteFunc([]string{h.web(), h.maku(), h.mcp()}, func(s string) bool { return s == "" })
}

// bearerClients are the clients whose access token is itself the credential: maku's, and the direct
// connection's. One equal to the web UI's is left out: its bearer would be a web session (review M5).
func (h *Humans) bearerClients() []string {
	web := h.web()
	return slices.DeleteFunc([]string{h.maku(), h.mcp()}, func(s string) bool { return s == "" || s == web })
}
```

In `Authenticate`, replace the block that begins `// maku sends its own access token as the bearer (phase 6).` and ends before `idClient, err := h.checkIDClaims(c)` with:

```go
	// maku and the direct connection's client send their own access token as the bearer.
	if bearers := h.bearerClients(); len(bearers) > 0 {
		if client, err := h.checkAccessClaims(c); err == nil && slices.Contains(bearers, client) {
			return h.principal(r.Context(), c, client, c.ExpiresAt.Time, raw), nil
		}
	}
```

In `authenticateID`, the CLI branch stays exactly as it is (`client == cli`): token use `id` never admits the MCP client, and Task 2 refuses that configuration. After the CLI branch add:

```go
	if mcp := h.mcp(); mcp != "" && client == mcp {
		return Principal{}, fmt.Errorf("%w: the direct connection presents an access token", ErrUnauthenticated)
	}
```

Wire it. In `internal/app/jwks.go`, add to the `authn.HumanOptions` literal `MCP: mcpClientFile(h),` and below `humanAudience` add:

```go
// mcpClientFile reads the direct connection's client id (human.mcp.direct), "" while it is off.
func mcpClientFile(h config.HumanConfig) func() string {
	if !h.MCP.Direct.Enabled {
		return func() string { return "" }
	}
	return idFile(h.MCP.Direct.ClientIDFile)
}
```

In the same file, the sponsored block: change `web, maku := idFile(h.ClientIDFile), idFile(h.RoomctlClientIDFile)` to add `mcp := mcpClientFile(h)` and `Exclude: func() []string { return []string{web(), maku(), mcp()} }` (read `internal/authn/sponsored.go:81-90` first: an empty string in `Exclude` must not match an empty client id; if it can, filter the empty ones as `clients()` does). In `internal/app/seams.go`, `checkBrokerSecrets`: append `h.MCP.Direct.ClientIDFile` to `files` (an empty path is skipped by `install.CheckFiles`; confirm with `grep -n 'func CheckFiles' -A12 internal/install/*.go`).

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/authn ./internal/app -race -count=1
```

Expected: `ok` twice. `TestHumansAuthenticate` and `TestHumansAuthenticateSingleVerificationPerToken` must still pass unchanged: the bearer is still verified once.

- [ ] **Step 5: Commit.**

```bash
git add internal/authn/humans.go internal/authn/humans_test.go internal/app/jwks.go internal/app/seams.go
git commit -m "feat(authn): accept the direct MCP client's access token as a bearer"
```

---

## Task 4: `/mcp` accepts either client, and still never the web's

**Files:**
- Create: `internal/humanapi/mcpdirect.go`, `internal/humanapi/mcpdirect_test.go`
- Modify: `internal/humanapi/server.go` (`Server` struct, after the `MCP bool` field), `internal/humanapi/mcp.go` (the client check in `mcp`), `internal/app/broker.go` (`humanServer`)

**Interfaces:**
- Produces: `Server.MCPDirect bool`, `Server.MCPClient func() string`, `(s *Server) mcpClient() string`, `(s *Server) isMCPClient(p authn.Principal) bool`, `(s *Server) mcpAdmits(p authn.Principal) bool`. Test helpers `mcpDirectOn` (an `option`) and `viaMCP(user string, kv ...string) http.Header`, which slice 4's tests reuse.

- [ ] **Step 1: Write the failing test.** Create `internal/humanapi/mcpdirect_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/fanout"
)

const publicMCP = "https://rooms.example.test"

// mcpDirectOn serves /mcp with the direct connection on: maku's client id is "maku", the direct
// connection's "maku-mcp".
func mcpDirectOn(s *Server, h *fanout.Hub, v *hubView) {
	mcpOn(s, h, v)
	s.MCPDirect, s.MCPClient = true, func() string { return "maku-mcp" }
	s.PublicURL, s.Issuer = publicMCP, "https://auth.example.test"
}

// viaMCP is user's request with the direct connection's token, with extra header pairs.
func viaMCP(user string, kv ...string) http.Header {
	return header(user, append([]string{"X-Test-Client", "maku-mcp"}, kv...)...)
}

// The direct connection's client drives /mcp beside maku's; the web client's token still never does.
func TestMCPTakesTheDirectClientToo(t *testing.T) {
	e := setup(t, mcpDirectOn)
	for name, c := range map[string]struct {
		h    http.Header
		want int
	}{
		"the direct client":      {viaMCP("dev"), http.StatusOK},
		"maku, as before":        {viaRoomctl("dev"), http.StatusOK},
		"a web session":          {header("dev"), http.StatusForbidden},
		"another client":         {header("dev", "X-Test-Client", "other"), http.StatusForbidden},
		"not in an agents group": {viaMCP("stranger"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _ := rpc(t, e, c.h, "ping", nil); code != c.want {
				t.Fatalf("%d, want %d", code, c.want)
			}
		})
	}
	if !strings.Contains(scrape(t, e), `rooms_rejected_actions_total{reason="mcp_needs_maku"} 2`) {
		t.Fatal("refusals uncounted")
	}
	off := setup(t, mcpOn)
	if code, _ := rpc(t, off, viaMCP("dev"), "ping", nil); code != http.StatusForbidden {
		t.Fatalf("off, the direct client is any other client: %d", code)
	}
	asWeb := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.WebClient = func() string { return "maku-mcp" } })
	if code, _ := rpc(t, asWeb, viaMCP("dev"), "ping", nil); code != http.StatusForbidden {
		t.Fatalf("a direct client that is the web client admits nobody: %d", code)
	}
	noMaku := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.RoomctlClient = nil })
	if code, _ := rpc(t, noMaku, viaMCP("dev"), "ping", nil); code != http.StatusOK {
		t.Fatalf("the direct client needs no maku client: %d", code)
	}
}
```

If slice 2 removed `ping` from the 2025-11-25 path, use `tools/list` in place of `"ping"` throughout this plan's tests (2026-07-28 removed `ping`; the header-versioned generations keep it).

- [ ] **Step 2: Run and see it fail.**

```bash
go test ./internal/humanapi -run TestMCPTakesTheDirectClientToo -race -count=1
```

Expected: build failure, `s.MCPDirect undefined`.

- [ ] **Step 3: Implement.** In `Server`, after the `MCP bool` field:

```go
	// MCPDirect is human.mcp.direct.enabled: the direct connection (no maku binary). On, /mcp also
	// accepts MCPClient's tokens, serves the OAuth protected-resource metadata, answers 401 with a
	// challenge and reads no forwarded identity header. Off, /mcp is as it was.
	MCPDirect bool
	// MCPClient is the direct connection's client id, read at use like WebClient.
	MCPClient func() string
```

Create `internal/humanapi/mcpdirect.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"github.com/Smana/maku/internal/authn"
)

// The direct connection (human.mcp.direct): a coding agent signs in with one public client and calls
// /mcp with its own access token, around oauth2-proxy. Everything it adds is in this file, and all
// of it is off unless Server.MCPDirect is set.

// mcpClient is the direct connection's client id, read at use; "" while it is off or unreadable.
func (s *Server) mcpClient() string {
	if !s.MCPDirect || s.MCPClient == nil {
		return ""
	}
	return s.MCPClient()
}

// isMCPClient reports whether p's token was issued to the direct connection's client.
func (s *Server) isMCPClient(p authn.Principal) bool {
	cli := s.mcpClient()
	return cli != "" && p.ClientID == cli
}

// mcpAdmits reports whether p's client may drive /mcp for a human: maku's or the direct
// connection's, and never one that is also the web UI's (P18: nothing on /mcp carries the web UI's
// standing, and no page reaches it with the cookie).
func (s *Server) mcpAdmits(p authn.Principal) bool {
	web := ""
	if s.WebClient != nil {
		web = s.WebClient()
	}
	for _, cli := range []string{s.roomctlClient(), s.mcpClient()} {
		if cli != "" && cli != web && p.ClientID == cli {
			return true
		}
	}
	return false
}
```

In `internal/humanapi/mcp.go`, in `mcp`, replace the condition of the client check (`if cli := s.roomctlClient(); cli == "" || (s.WebClient != nil && cli == s.WebClient()) || p.ClientID != cli {`) with `if !s.mcpAdmits(p) {`, keep its body, and reword the comment above it to "Only maku's token, or the direct connection's, drives the MCP server for a human: a web session never does…". In `internal/app/broker.go`, `humanServer`: add to the `humanapi.Server` literal `MCPDirect: h.MCP.Direct.Enabled, MCPClient: mcpClientFile(h),`.

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi -run 'TestMCP' -race -count=1 && go test ./internal/app -race -count=1
```

Expected: `ok`; `TestMCPTakesRoomctlTokensOnly` passes unchanged.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpdirect.go internal/humanapi/mcpdirect_test.go internal/humanapi/server.go internal/humanapi/mcp.go internal/app/broker.go
git commit -m "feat(humanapi): admit the direct MCP client on /mcp"
```

---

## Task 5: Protected-resource metadata and the `401` challenge

**Files:**
- Modify: `internal/humanapi/mcpdirect.go`, `internal/humanapi/mcpdirect_test.go`
- Modify: `internal/humanapi/server.go` (`Routes`, inside `if s.MCP {`), `internal/humanapi/mcp.go` (`mcp`, the `s.principal(w, r)` call)

**Interfaces:**
- Consumes: `Server.PublicURL`, `Server.Issuer`, `Server.Scopes`, `Server.Preset`, `Server.ProjectID` (all existing).
- Produces: `GET /.well-known/oauth-protected-resource` and `GET /.well-known/oauth-protected-resource/mcp`; `(s *Server) mcpChallenge() string`; `(s *Server) mcpScopes() []string`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/humanapi/mcpdirect_test.go` (add `"encoding/json"`, `"io"` and `"slices"` to the imports):

```go
func getPath(t *testing.T, e env, path string, h http.Header) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	r, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, r.Header, string(b)
}

// RFC 9728: the metadata names the resource, the authorization server and the scopes, to anyone.
func TestMCPProtectedResourceMetadata(t *testing.T) {
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Scopes, s.ProjectID = []string{"groups"}, func() string { return "29184" }
	})
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		t.Run(path, func(t *testing.T) {
			code, hdr, body := getPath(t, e, path, http.Header{})
			var m struct {
				Resource             string   `json:"resource"`
				AuthorizationServers []string `json:"authorization_servers"`
				ScopesSupported      []string `json:"scopes_supported"`
				BearerMethods        []string `json:"bearer_methods_supported"`
			}
			if code != http.StatusOK || json.Unmarshal([]byte(body), &m) != nil || hdr.Get("Content-Type") != "application/json" {
				t.Fatalf("%d %s %q", code, hdr.Get("Content-Type"), body)
			}
			if m.Resource != publicMCP+"/mcp" || !slices.Equal(m.AuthorizationServers, []string{"https://auth.example.test"}) ||
				!slices.Equal(m.BearerMethods, []string{"header"}) ||
				!slices.Equal(m.ScopesSupported, []string{"openid", "profile", "email", "offline_access", "groups", "urn:zitadel:iam:org:project:id:29184:aud"}) {
				t.Fatalf("%+v", m)
			}
			if hdr.Get("Cache-Control") != "public, max-age=300" {
				t.Fatalf("Cache-Control %q", hdr.Get("Cache-Control"))
			}
		})
	}
	generic := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Preset = "generic" })
	if _, _, body := getPath(t, generic, "/.well-known/oauth-protected-resource", http.Header{}); strings.Contains(body, "urn:zitadel") {
		t.Fatalf("a generic issuer is asked for no ZITADEL scope: %s", body)
	}
	for name, off := range map[string]env{"direct off": setup(t, mcpOn), "/mcp off": setup(t)} {
		for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
			if code, _, _ := getPath(t, off, path, http.Header{}); code != http.StatusNotFound {
				t.Fatalf("%s: %s answers %d, want 404", name, path, code)
			}
		}
	}
}

// An unauthenticated or invalid POST /mcp says where to sign in; off, it says nothing, as today.
func TestMCPChallenge(t *testing.T) {
	const want = `Bearer resource_metadata="https://rooms.example.test/.well-known/oauth-protected-resource/mcp", scope="openid profile email offline_access"`
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Preset = "generic" })
	for name, h := range map[string]http.Header{"no token": header(""), "an expired token": viaMCP("dev", "X-Test-TTL", "-1m")} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			req.Header = h.Clone()
			r, err := e.ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			if r.StatusCode != http.StatusUnauthorized || r.Header.Get("WWW-Authenticate") != want {
				t.Fatalf("%d %q", r.StatusCode, r.Header.Get("WWW-Authenticate"))
			}
		})
	}
	for name, c := range map[string]struct {
		e env
		h http.Header
	}{
		"a refusal that is not about the token": {e, header("dev")},          // 403 mcp_needs_maku
		"a good call":                           {e, viaMCP("dev")},          // 200
		"direct off":                            {setup(t, mcpOn), header("")}, // 401, as today
	} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, c.e.ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			req.Header = c.h.Clone()
			r, err := c.e.ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			if got := r.Header.Get("WWW-Authenticate"); got != "" {
				t.Fatalf("%d carries a challenge: %q", r.StatusCode, got)
			}
		})
	}
}
```

- [ ] **Step 2: Run and see them fail.**

```bash
go test ./internal/humanapi -run 'TestMCPProtectedResourceMetadata|TestMCPChallenge' -race -count=1
```

Expected: FAIL, the metadata paths answer `404` and the `401` carries no `WWW-Authenticate`.

- [ ] **Step 3: Implement.** Append to `internal/humanapi/mcpdirect.go` (imports become `cmp`, `net/http`, `slices`, `strings`, `authn`, `config`):

```go
// The metadata paths (RFC 9728): the well-known one, and the form suffixed with the resource's path,
// which a client derives from the URL it was given. Both answer the same document.
const (
	mcpMetadataPath   = "/.well-known/oauth-protected-resource"
	mcpResourceSuffix = "/mcp"
)

// mcpBaseScopes are what every sign-in asks for; human.scopes adds to them, as for maku login.
var mcpBaseScopes = []string{"openid", "profile", "email", "offline_access"}

// mcpScopes are the scopes a direct sign-in asks for. Under the zitadel preset the last one puts the
// project in the token's aud, which the broker requires (ruling AS): maku login asks for the same.
func (s *Server) mcpScopes() []string {
	out := slices.Clone(mcpBaseScopes)
	for _, sc := range s.Scopes {
		if !slices.Contains(out, sc) {
			out = append(out, sc)
		}
	}
	if cmp.Or(s.Preset, config.PresetZITADEL) == config.PresetZITADEL && s.ProjectID != nil {
		if id := s.ProjectID(); id != "" {
			out = append(out, "urn:zitadel:iam:org:project:id:"+id+":aud")
		}
	}
	return out
}

func (s *Server) mcpResource() string { return strings.TrimSuffix(s.PublicURL, "/") + mcpResourceSuffix }

// mcpMetadata is GET of either metadata path: the resource, its authorization server (the
// configured issuer) and the scopes. No authentication: it tells a client where to sign in.
func (s *Server) mcpMetadata(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
		BearerMethods        []string `json:"bearer_methods_supported"`
	}{s.mcpResource(), []string{s.Issuer}, s.mcpScopes(), []string{"header"}})
}

// mcpChallenge is the WWW-Authenticate of a 401 on /mcp: where the metadata is, and what to ask for.
func (s *Server) mcpChallenge() string {
	return `Bearer resource_metadata="` + strings.TrimSuffix(s.PublicURL, "/") + mcpMetadataPath + mcpResourceSuffix +
		`", scope="` + strings.Join(s.mcpScopes(), " ") + `"`
}

// challenged adds the challenge to a 401 written through it, and to nothing else.
type challenged struct {
	http.ResponseWriter
	challenge string
}

func (c *challenged) WriteHeader(code int) {
	if code == http.StatusUnauthorized {
		c.Header().Set("WWW-Authenticate", c.challenge)
	}
	c.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the connection's own writer.
func (c *challenged) Unwrap() http.ResponseWriter { return c.ResponseWriter }
```

`PublicURL`, the issuer and a scope are config values; none may hold `"` or a control character or the header would be malformed. `config` already refuses a `publicURL` that is not a URL; scopes are checked by `human.scopes`' validation (`grep -n 'human.scopes' internal/config/config.go`). If that check does not exclude `"` and whitespace, add `strings.ContainsAny(sc, "\" \t\r\n\\")` to it with a test case in `internal/config`, in this task.

In `Routes`, inside `if s.MCP {`, after the `/mcp` handlers:

```go
		if s.MCPDirect {
			// No authentication, by RFC 9728: off, both paths are the mux's 404.
			mux.HandleFunc("GET "+mcpMetadataPath, s.mcpMetadata)
			mux.HandleFunc("GET "+mcpMetadataPath+mcpResourceSuffix, s.mcpMetadata)
		}
```

In `mcp`, replace `if p, ok = s.principal(w, r); !ok {` with:

```go
		auth := w
		if s.MCPDirect {
			auth = &challenged{ResponseWriter: w, challenge: s.mcpChallenge()}
		}
		if p, ok = s.principal(auth, r); !ok {
```

Only `s.principal` writes through `auth`; the rest of the handler keeps `w`.

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi -run 'TestMCP|TestWellKnown' -race -count=1
```

Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpdirect.go internal/humanapi/mcpdirect_test.go internal/humanapi/server.go internal/humanapi/mcp.go
git commit -m "feat(humanapi): serve OAuth protected-resource metadata and challenge /mcp"
```

---

## Task 6: No forwarded identity header on `/mcp`, and the call bound still holds

**Files:**
- Modify: `internal/humanapi/mcpdirect.go`, `internal/humanapi/mcpdirect_test.go`, `internal/humanapi/mcp.go` (`mcp`, first lines), `internal/humanapi/mcp_timeout_test.go`

**Interfaces:**
- Produces: `var mcpForwardedHeaders []string`, `stripForwarded(r *http.Request)`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/humanapi/mcpdirect_test.go` (add `"github.com/Smana/maku/internal/authn"` and `"sync"`):

```go
// seenHeaders is headerAuth that records the headers each request reached it with.
type seenHeaders struct {
	mu   sync.Mutex
	last http.Header
}

func (a *seenHeaders) Authenticate(r *http.Request) (authn.Principal, error) {
	a.mu.Lock()
	a.last = r.Header.Clone()
	a.mu.Unlock()
	return headerAuth{}.Authenticate(r)
}

// Security invariant: on the bypassed path /mcp trusts the bearer only. Each forwarded identity
// header is sent, and none reaches the authenticator or changes the answer.
func TestMCPDirectReadsNoForwardedIdentityHeader(t *testing.T) {
	auth := &seenHeaders{}
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans = auth })
	_, plain := rpc(t, e, viaMCP("dev"), "tools/list", nil)
	want, _ := json.Marshal(plain["result"])
	for _, name := range mcpForwardedHeaders {
		t.Run(name, func(t *testing.T) {
			code, out := rpc(t, e, viaMCP("dev", name, "agents-admin"), "tools/list", nil)
			got, _ := json.Marshal(out["result"])
			auth.mu.Lock()
			reached := auth.last.Get(name)
			auth.mu.Unlock()
			if code != http.StatusOK || string(got) != string(want) || reached != "" {
				t.Fatalf("%d, reached the authenticator as %q, result changed: %v", code, reached, string(got) != string(want))
			}
		})
	}
	if len(mcpForwardedHeaders) != 10 {
		t.Fatalf("%d headers: the list is the proxy's ten identity headers", len(mcpForwardedHeaders))
	}
	off := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans = auth })
	rpc(t, off, viaRoomctl("dev", "X-Forwarded-Access-Token", "t"), "tools/list", nil)
	auth.mu.Lock()
	defer auth.mu.Unlock()
	if auth.last.Get("X-Forwarded-Access-Token") != "t" {
		t.Fatal("off, /mcp is behind the proxy and reads what it forwards, as today")
	}
}
```

In `internal/humanapi/mcp_timeout_test.go`, add (and add `"github.com/Smana/maku/internal/fanout"` if the option needs it):

```go
// The bypass removes oauth2-proxy's cap, so the broker's own per-call bound is the only one left:
// it holds on the direct path exactly as on the proxied one.
func TestMCPTimeoutHoldsOnTheDirectPath(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), "POST", "/mcp", nil)
	r.Header.Set("X-Forwarded-Access-Token", "t")
	ctx, cancel := mcpContext(r)
	defer cancel()
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > mcpTimeout {
		t.Fatalf("a direct call has no bound within %v", mcpTimeout)
	}
	if routeTimeout < mcpTimeout {
		t.Fatalf("the route's write deadline (%v) cuts a call before its own bound (%v)", routeTimeout, mcpTimeout)
	}
}
```

Slice 4 changes this bound for `wait`; this test pins that the bound exists now.

- [ ] **Step 2: Run and see it fail.**

```bash
go test ./internal/humanapi -run 'TestMCPDirectReadsNoForwardedIdentityHeader|TestMCPTimeout' -race -count=1
```

Expected: build failure, `undefined: mcpForwardedHeaders`.

- [ ] **Step 3: Implement.** Append to `internal/humanapi/mcpdirect.go`:

```go
// mcpForwardedHeaders are the identity headers oauth2-proxy sets on what it forwards. On the direct
// path nothing in front of the broker sets them, so whatever arrives under these names is the
// caller's own word: each is dropped before the request is authenticated. The umbrella chart's
// route removes the same names at the gateway (afumbrella.identityHeaders).
var mcpForwardedHeaders = []string{
	authn.ForwardedAccessHeader,
	"X-Forwarded-User", "X-Forwarded-Email", "X-Forwarded-Groups", "X-Forwarded-Preferred-Username",
	"X-Auth-Request-User", "X-Auth-Request-Email", "X-Auth-Request-Groups", "X-Auth-Request-Preferred-Username",
	"X-Auth-Request-Access-Token",
}

// stripForwarded drops every forwarded identity header from r.
func stripForwarded(r *http.Request) {
	for _, h := range mcpForwardedHeaders {
		r.Header.Del(h)
	}
}
```

In `mcp`, as the first statement of the function:

```go
	if s.MCPDirect {
		stripForwarded(r) // the direct path trusts the bearer only
	}
```

It runs before `s.sponsoredPrincipal(r)` too: a sponsored bearer reads no header either.

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi -run 'TestMCP' -race -count=1
```

Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpdirect.go internal/humanapi/mcpdirect_test.go internal/humanapi/mcp.go internal/humanapi/mcp_timeout_test.go
git commit -m "feat(humanapi): drop forwarded identity headers on the direct /mcp path"
```

---

## Task 7: Approval routes refuse the direct client (`403 mcp_no_approval`)

**Files:**
- Modify: `internal/humanapi/mcpdirect.go` (the wrapper and the reason)
- Modify: `internal/humanapi/grants.go:110-111`, `internal/humanapi/policy.go:111-114`, `internal/humanapi/server.go` (the `coordinationConfirmRoute` and `slackDecidePath` registrations), `internal/humanapi/chatacts.go:98`, `internal/humanapi/ws.go` (`viewer.act`)
- Create: `internal/humanapi/approvalroutes_test.go`

**Interfaces:**
- Consumes: `s.isMCPClient`, `s.rejected`, `viaMCP`, `mcpDirectOn`, `sendJSON(t, e, method, path, h, body) (int, string)` (`internal/humanapi/coordination_write_test.go:70`).
- Produces: `const reasonMCPNoApproval = "mcp_no_approval"`, `(s *Server) noMCPApproval(next http.HandlerFunc) http.HandlerFunc`.

- [ ] **Step 1: Write the failing tests.** Create `internal/humanapi/approvalroutes_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/wire"
)

// routeClass says, for every route of this package that is not a GET, whether it records an approval
// of a merge, a push or a spend (D5). The key is the pattern as the source spells it. An approval
// route is registered through s.noMCPApproval; any other says in a word why it is not one. A route
// that is in neither state fails TestEveryMutatingRouteIsClassified: add it here, on purpose.
const approval = "approval"

var routeClass = map[string]string{
	`"POST /api/approval-memory/grants"`:                approval,
	`"POST /api/approval-memory/grants/{id}/{action}"`:  approval,
	`"POST /api/policy/promotions"`:                     approval,
	`"POST /api/policy/promotions/{id}"`:                approval,
	`"POST /api/policy/exceptions"`:                     approval,
	`"POST /api/policy/exceptions/{id}"`:                approval,
	`"POST /api/coordinations/{task}/confirmations"`:    approval,
	`"POST " + slackDecidePath`:                         approval,
	`"POST " + chatDecidePath`:                          approval,

	`"POST /api/approval-memory/preview"`:                    "a preview: records nothing",
	`"POST /api/policy/repositories/{owner}/{name}/preview"`:  "a preview",
	`"POST /api/policy/repositories/{owner}/{name}/backtest"`: "a replay: records nothing",
	`"POST /api/policy/repositories/{owner}/{name}/drill"`:    "a drill: merges nothing",
	`"POST /api/policy/policies/{name}/preview"`:              "a preview",
	`"POST /api/rooms"`:                                       "a start",
	`"POST /api/handoffs"`:                                    "a plan",
	`"POST /api/handoffs/{id}/check"`:                         "a check",
	`"POST /api/handoffs/{id}/start"`:                         "a start: what the start tool does",
	`"POST /api/workflows/dry-run"`:                           "a dry run",
	`"PUT /api/coordinations/{task}/draft"`:                   "a draft",
	`"POST /api/coordinations/{task}/recovery"`:               "a recovery of a failed child, web only",
	`"POST /api/lessons"`:                                     "a lesson",
	`"PATCH /api/lessons/{owner}/{name}/{number}"`:            "a lesson",
	`"POST /api/lessons/{owner}/{name}/{number}/actions"`:     "a lesson",
	`"POST /api/routines/{owner}/{name}/preview"`:             "a preview",
	`"POST /api/routines/{owner}/{name}/{routine}/runs"`:      "a start",
	`"POST /api/routines/{owner}/{name}/{routine}/pause"`:     "a pause",
	`"POST /api/routines/{owner}/{name}/{routine}/resume"`:    "a resume",
	`"PUT /api/routines/{owner}/{name}/{routine}"`:            "a routine's settings",
	`"POST /link/github/start"`:                               "the caller's own account link",
	`"POST /link/github/confirm"`:                             "the caller's own account link",
	`"POST /link/github/unlink"`:                              "the caller's own account link",
	`"DELETE /api/links/github/{sub}"`:                        "an admin's unlink",
	`"POST " + base`:                                          "the caller's own chat link",
	`"POST " + base + "/unlink"`:                              "the caller's own chat link",
	`"PUT " + chatThreadsPath`:                                "a thread binding, sponsored",
	`"PATCH " + chatThreadsPath + "/{room}"`:                  "a thread binding, sponsored",
	`"POST " + chatTasksPath`:                                 "a start from chat, sponsored",
	`"POST " + r.path`:                                        "stop, retry, answer, plan, split, steer, amend: task acts, sponsored",
	`"POST " + slackStopPath`:                                 "a stop, sponsored",
	`"POST " + slackRetryPath`:                                "a retry, sponsored",
	`"POST " + slackAnswerPath`:                               "an answer, sponsored",
	`"POST " + chatVerifyPath`:                                "a signature check",
	`"POST /mcp"`:                                             "the MCP server: no tool approves",
	`"/mcp"`:                                                  "405 for every other method",
}

// registered parses the package and returns every mux.Handle / mux.HandleFunc call's pattern and
// handler, as the source spells them.
func registered(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
				return true
			}
			if recv, ok := sel.X.(*ast.Ident); !ok || recv.Name != "mux" {
				return true
			}
			out[types.ExprString(call.Args[0])] = types.ExprString(call.Args[1])
			return true
		})
	}
	return out
}

func TestEveryMutatingRouteIsClassified(t *testing.T) {
	routes := registered(t)
	if len(routes) < 40 {
		t.Fatalf("only %d routes found: the scan no longer reads this package's registrations", len(routes))
	}
	var mutating []string
	for pattern, handler := range routes {
		if strings.HasPrefix(pattern, `"GET `) {
			continue
		}
		mutating = append(mutating, pattern)
		class, ok := routeClass[pattern]
		switch wrapped := strings.HasPrefix(handler, "s.noMCPApproval("); {
		case !ok:
			t.Errorf("%s is not classified: add it to routeClass as an approval, or say why it is not one", pattern)
		case class == approval && !wrapped:
			t.Errorf("%s approves, and is not registered through s.noMCPApproval (it is %s)", pattern, handler)
		case class != approval && wrapped:
			t.Errorf("%s is wrapped in s.noMCPApproval, and routeClass says it is %q", pattern, class)
		}
	}
	for _, pattern := range slices.Sorted(maps.Keys(routeClass)) {
		if !slices.Contains(mutating, pattern) {
			t.Errorf("routeClass names %s, which no mux registers any more: remove it", pattern)
		}
	}
}

// approvalCalls are the approval routes as a client calls them: one per approval entry of routeClass.
var approvalCalls = []struct{ method, path string }{
	{http.MethodPost, "/api/approval-memory/grants"},
	{http.MethodPost, "/api/approval-memory/grants/g1/suspend"},
	{http.MethodPost, "/api/policy/promotions"},
	{http.MethodPost, "/api/policy/promotions/p1"},
	{http.MethodPost, "/api/policy/exceptions"},
	{http.MethodPost, "/api/policy/exceptions/x1"},
	{http.MethodPost, "/api/coordinations/" + roomID + "/confirmations"},
	{http.MethodPost, slackDecidePath},
	{http.MethodPost, chatDecidePath},
}

// every registers every approval route: the values exist only so that Routes mounts them, and the
// refusal answers before any is used.
func every(s *Server, _ *fanout.Hub, _ *hubView) {
	s.Grants, s.Policy = &memGrants{}, &Policy{}
	s.CoordinationViews, s.CoordinationWrites = &fakeCoordinations{}, &fakeGateway{}
	s.SlackDecide, s.ChatDecide = &SlackDecider{}, &SlackDecider{}
	s.ChatProof, s.ChatLinks = &ChatProof{}, chatLinkTable{}
}

// D5: a token of the direct connection's client approves nothing, on any approval route.
func TestApprovalRoutesRefuseTheMCPClient(t *testing.T) {
	n := 0
	for _, class := range routeClass {
		if class == approval {
			n++
		}
	}
	if n != len(approvalCalls) {
		t.Fatalf("%d approval routes are classified and %d are called: keep the two lists in step", n, len(approvalCalls))
	}
	e := setup(t, mcpDirectOn, every)
	for _, c := range approvalCalls {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			h := viaMCP("dev", "Content-Type", "application/json", "Origin", publicMCP)
			if code, body := sendJSON(t, e, c.method, c.path, h, map[string]any{}); code != http.StatusForbidden || strings.TrimSpace(body) != reasonMCPNoApproval {
				t.Fatalf("%d %q, want 403 %s", code, body, reasonMCPNoApproval)
			}
		})
	}
	if want := `rooms_rejected_actions_total{reason="mcp_no_approval"} ` + "9"; !strings.Contains(scrape(t, e), want) {
		t.Fatalf("refusals uncounted, want %s", want)
	}
	// Another client's refusal is its own route's, never this one.
	if code, body := sendJSON(t, e, http.MethodPost, "/api/approval-memory/grants", viaRoomctl("dev", "Content-Type", "application/json"), map[string]any{}); strings.Contains(body, reasonMCPNoApproval) {
		t.Fatalf("maku's token met the MCP refusal: %d %q", code, body)
	}
	// Off, the wrapper is transparent: the same header is any other client.
	off := setup(t, mcpOn, every)
	if _, body := sendJSON(t, off, http.MethodPost, "/api/approval-memory/grants", viaMCP("dev"), map[string]any{}); strings.Contains(body, reasonMCPNoApproval) {
		t.Fatalf("off, nothing is refused as the MCP client: %q", body)
	}
}

// The room connection's decide act is the eleventh approval door: refused in the frame's ack.
func TestRoomDecideRefusesTheMCPClient(t *testing.T) {
	e := setup(t, mcpDirectOn)
	v := &viewer{s: e.srv, life: context.Background(), p: authn.Principal{ID: "human:own", ClientID: "maku-mcp"}, id: roomID}
	ack := v.act(wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 3, Action: []byte(`{"kind":"decide","approvalId":"ap1","decision":"approved"}`)})
	if ack.Rejected != reasonMCPNoApproval {
		t.Fatalf("ack %+v", ack)
	}
	if !strings.Contains(scrape(t, e), `rooms_rejected_actions_total{reason="mcp_no_approval"} 1`) {
		t.Fatal("refusal uncounted")
	}
	other := v.act(wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 4, Action: []byte(`{"kind":"message","text":"x","delivery":"none"}`)})
	if other.Rejected == reasonMCPNoApproval {
		t.Fatalf("only decide is an approval: %+v", other)
	}
}
```

Notes for whoever runs it: add `"path/filepath"` to the imports (the test runs in the package's directory, so `*.go` is the package). A handler registered through `mux.Handle` with wrappers (`withCSP(…)`) is keyed by its pattern like any other. The first run of `TestEveryMutatingRouteIsClassified` is also the audit: it prints every route `routeClass` misses or misspells (slices 1 and 2 may have added some; a pattern built another way prints under its own spelling). Classify each by the table "Approval routes" above. If a zero value in `every` makes `Routes` panic at registration (not at call), give that one field the fake its own test file uses (`grantsOn`, `policyOn`, `slackDecideOn`, `chatActsOn`, `writesOn`).

- [ ] **Step 2: Run and see them fail.**

```bash
go test ./internal/humanapi -run 'TestEveryMutatingRouteIsClassified|TestApprovalRoutesRefuseTheMCPClient|TestRoomDecideRefusesTheMCPClient' -race -count=1
```

Expected: build failure, `undefined: reasonMCPNoApproval`.

- [ ] **Step 3: Implement.** Append to `internal/humanapi/mcpdirect.go`:

```go
// reasonMCPNoApproval refuses an approval to a token of the direct connection's client (D5): no
// merge, push or spend is approved over MCP, whoever the token's human is. The refusal is on the
// routes, not in the tool list: a client that calls the HTTP API with its MCP token meets it too.
const reasonMCPNoApproval = "mcp_no_approval"

// noMCPApproval guards an approval route. While the direct connection is on, a request whose bearer
// is a valid token of its client is answered 403 mcp_no_approval and counted, before the route's own
// checks. Anything else reaches next untouched: an invalid token, another client, a sponsored
// bearer are next's to judge. Off, it is next.
func (s *Server) noMCPApproval(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.mcpClient() != "" {
			if p, err := s.Humans.Authenticate(r); err == nil && s.isMCPClient(p) {
				s.rejected(r.Context(), reasonMCPNoApproval)
				http.Error(w, reasonMCPNoApproval, http.StatusForbidden)
				return
			}
		}
		next(w, r)
	}
}
```

The second `Authenticate` (next runs its own) verifies a signature against cached keys; approvals are rare, and off it never runs.

Wrap each registration, changing nothing else on the line:

| File | Line today | Becomes |
|---|---|---|
| `grants.go` | `mux.HandleFunc("POST /api/approval-memory/grants", s.createGrant)` | `…, s.noMCPApproval(s.createGrant))` |
| `grants.go` | `mux.HandleFunc("POST /api/approval-memory/grants/{id}/{action}", s.moveGrant)` | `…, s.noMCPApproval(s.moveGrant))` |
| `policy.go` | `"POST /api/policy/promotions", s.requestPromotion` | `s.noMCPApproval(s.requestPromotion)` |
| `policy.go` | `"POST /api/policy/promotions/{id}", s.movePromotion` | `s.noMCPApproval(s.movePromotion)` |
| `policy.go` | `"POST /api/policy/exceptions", s.requestException` | `s.noMCPApproval(s.requestException)` |
| `policy.go` | `"POST /api/policy/exceptions/{id}", s.decideException` | `s.noMCPApproval(s.decideException)` |
| `server.go` | `"POST /api/coordinations/{task}/confirmations", s.coordinationConfirmRoute` | `s.noMCPApproval(s.coordinationConfirmRoute)` |
| `server.go` | `mux.HandleFunc("POST "+slackDecidePath, s.slackDecide)` | `s.noMCPApproval(s.slackDecide)` |
| `chatacts.go` | `mux.HandleFunc("POST "+chatDecidePath, s.chatActRoute(ChatDecide))` | `s.noMCPApproval(s.chatActRoute(ChatDecide))` |

In `internal/humanapi/ws.go`, `viewer.act`, after the `refuse` closure is defined and before `if v.s.Actor == nil {`:

```go
	if v.s.isMCPClient(v.p) {
		// D5: the direct connection's token decides no approval, on this connection either.
		var a Action
		if json.Unmarshal(f.Action, &a) == nil && a.Kind == "decide" {
			v.s.rejected(v.life, reasonMCPNoApproval)
			return refuse(reasonMCPNoApproval)
		}
	}
```

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi -race -count=1
```

Expected: `ok` for the whole package: the grant, policy, coordination, Slack and chat tests are untouched by a wrapper that is transparent to every other client.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpdirect.go internal/humanapi/approvalroutes_test.go internal/humanapi/grants.go internal/humanapi/policy.go internal/humanapi/server.go internal/humanapi/chatacts.go internal/humanapi/ws.go
git commit -m "feat(humanapi): refuse every approval route to the direct MCP client"
```

---

## Task 8: Charts: the client id, the direct route, the gateway's way in

**Files:**
- Modify: `charts/maku/templates/_helpers.tpl:476-482`, `charts/maku/values.yaml:195-203`, `charts/maku/values.schema.json` (`broker.oidc.keys`, `broker.human.mcp`), `charts/maku/tests/render.sh` (after `:666`), `charts/maku/README.md:28`
- Modify: `internal/install/secrets.go:121-125`
- Modify: `charts/agent-factory/templates/expose.yaml`, `charts/agent-factory/values.yaml:205-246`, `charts/agent-factory/tests/render.sh` (after `:873`), `charts/agent-factory/tests/expose.sh` (after `:144`)
- Create: `charts/agent-factory/templates/mcp-direct-netpol.yaml`

- [ ] **Step 1: Write the failing render assertions.** In `charts/maku/tests/render.sh`, after the `broker.oidc.existingSecret` id-file block (the assertion that a renamed key is followed, `:666`), following the file's own helper style (read the three lines above for the exact helper names; the block there renders with `--set broker.oidc.existingSecret=…` and reads the config with `yq`):

```bash
# The direct MCP connection's client id: broker.oidc.keys.mcp fills human.mcp.direct.clientIDFile
# only when the direct connection is on, and a path the block sets wins.
direct=(--set broker.oidc.existingSecret=ids --set broker.human.mcp.enabled=true --set broker.human.mcp.direct.enabled=true)
out=$(helm template t . "${oidcbase[@]}" "${direct[@]}")
[ "$(printf '%s' "$out" | yq 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml"' | yq '.human.mcp.direct.clientIDFile')" = "/etc/room-broker/oidc/mcp-client-id" ] \
  || fail "broker.oidc.keys.mcp does not fill human.mcp.direct.clientIDFile"
out=$(helm template t . "${oidcbase[@]}" --set broker.oidc.existingSecret=ids --set broker.human.mcp.enabled=true)
[ "$(printf '%s' "$out" | yq 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml"' | yq '.human.mcp | has("direct")')" = "false" ] \
  || fail "direct off renders a human.mcp.direct block"
```

`oidcbase` stands for the array of `--set` flags the neighbouring assertions pass (issuer, origin, groups): reuse that array under its real name, and the file's own `fail` function. In `charts/agent-factory/tests/render.sh`, after the timeouts assertions (`:872-873`), with the `exw` array the block above it defines:

```bash
# The direct MCP connection (human.mcp.direct): /mcp and the metadata paths go straight to the broker.
dx=("${exw[@]}" --set maku.broker.human.mcp.enabled=true --set maku.broker.human.mcp.direct.enabled=true)
routes "${dx[@]}"
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | ((.spec.rules | length) == 2 and .spec.rules[0].backendRefs == [{"name": "room-broker", "port": 8080}] and .spec.rules[0].matches == [{"path": {"type": "Exact", "value": "/mcp"}}, {"path": {"type": "Exact", "value": "/.well-known/oauth-protected-resource"}}, {"path": {"type": "Exact", "value": "/.well-known/oauth-protected-resource/mcp"}}] and .spec.rules[0].timeouts == {"request": "60s"} and .spec.rules[1].backendRefs == [{"name": "rooms-web-proxy", "port": 80}])' 'direct: /mcp and its metadata reach room-broker:8080, everything else the web front door'
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | (.spec.rules[0].filters[0].requestHeaderModifier.remove | length) == 13' 'direct: the identity headers are removed on the bypassed rule too'
routes "${exw[@]}"
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | (.spec.rules | length) == 1' 'direct off: one rule, as before'
```

`routes` and `jkind` are the functions defined at `:854-858`; match their real argument order. Add the Ingress twin after `:882`: with `expose.mode=ingress` and the two direct flags, the `rooms-web` Ingress has three `Exact` paths to `room-broker:8080` before the `Prefix /` path. In `charts/agent-factory/tests/expose.sh`, after `:144`: with the direct flags on, a NetworkPolicy named `room-broker-from-gateway` selects `app.kubernetes.io/name: room-broker`, admits port 8080 from `expose.networkPolicy.from`, and (cilium mode) a CiliumNetworkPolicy of the same name admits `fromEntities` on `"8080"`; with them off, neither renders. Keep `:136` and `:144` as they are: the broker's own policy still admits `rooms-web-proxy` alone.

- [ ] **Step 2: Run and see them fail.**

```bash
bash charts/maku/tests/render.sh; helm dependency build charts/agent-factory >/dev/null && bash charts/agent-factory/tests/render.sh; bash charts/agent-factory/tests/expose.sh
```

Expected: the maku chart fails on its schema (`keys.mcp` unknown is not yet reached; the first failure is `broker.oidc.keys.mcp does not fill…`), the umbrella on `direct: /mcp and its metadata reach room-broker:8080`.

- [ ] **Step 3: Implement the maku chart.** In `charts/maku/templates/_helpers.tpl`, inside `{{- if .existingSecret -}}` of `ap.human`, after the `projectIDFile` line:

```
{{- $mcp := $h.mcp | default dict -}}
{{- $direct := $mcp.direct | default dict -}}
{{- if and $direct.enabled (not $direct.clientIDFile) }}{{ $_ := set $direct "clientIDFile" (printf "/etc/room-broker/oidc/%s" (.keys.mcp | default "mcp-client-id")) }}{{ $_ := set $mcp "direct" $direct }}{{ $_ := set $h "mcp" $mcp }}{{ end -}}
```

`$h` is a deep copy (`:470`), so the values are not mutated. In `values.yaml`, add `mcp: mcp-client-id` under `oidc.keys` and extend the comment above `oidc:` with "and, with the direct MCP connection on, `human.mcp.direct.clientIDFile`"; in the `human:` comment (`:78-80`) add `direct: {enabled}` to the `mcp:` line. In `values.schema.json`: add `"mcp": {"type": "string", "minLength": 1, "pattern": "^[-._a-zA-Z0-9]+$"}` to `broker.oidc.keys.properties`, and under `broker.human.mcp.properties` add:

```json
"direct": {
  "description": "The direct MCP connection (no maku binary): /mcp also accepts the tokens of the client whose id is in clientIDFile.",
  "type": "object", "additionalProperties": false,
  "properties": {"enabled": {"type": "boolean"}, "clientIDFile": {"type": "string"}}
}
```

In `internal/install/secrets.go`, the `brokerOIDC` entry: add the key `{Name: "mcp-client-id", From: "broker.oidc.keys.mcp", Doc: "the direct MCP connection's client id (human.mcp.direct)"}` and extend `Doc` with `` `mcp.direct.clientIDFile` ``. Then `task chart:seams && task install:schemas` regenerate `_seams.tpl`, `website/content/docs/install/install-secrets.md` and `internal/install/schema/`: commit what they change. In `charts/maku/README.md:28`, name the new key in the `broker.oidc.keys` row.

- [ ] **Step 4: Implement the umbrella chart.** In `charts/agent-factory/templates/expose.yaml`, after the `$on` line:

```
{{- $mcpH := dig "broker" "human" "mcp" dict .Values.maku -}}
{{- $direct := and $on.web (dig "direct" "enabled" false $mcpH) -}}
{{- $directPaths := list "/mcp" "/.well-known/oauth-protected-resource" "/.well-known/oauth-protected-resource/mcp" -}}
```

In the HTTPRoute `rules:`, before `{{- if .exact }}`:

```
    {{- if and $direct (eq .key "web") }}
    # The direct MCP connection (human.mcp.direct): /mcp and its OAuth metadata go straight to the
    # broker, which trusts the bearer alone. The identity headers are removed here as on the rule below.
    - matches:
        {{- range $directPaths }}
        - path: {type: Exact, value: {{ . }}}
        {{- end }}
      filters:
        - type: RequestHeaderModifier
          requestHeaderModifier:
            remove: {{- include "afumbrella.identityHeaders" $ | nindent 14 }}
      backendRefs:
        - name: room-broker
          port: 8080
      # A bounded wait holds its call up to 50 s; the broker's own per-call bound is the limit.
      timeouts: {request: 60s}
    {{- end }}
```

In the Ingress `paths:`, before the existing `- path: {{ $svc.path }}` entry:

```
          {{- if and $direct (eq $svc.key "web") }}
          {{- range $directPaths }}
          - path: {{ . }}
            pathType: Exact
            backend:
              service:
                name: room-broker
                port: {number: 8080}
          {{- end }}
          {{- end }}
```

An Ingress has no header filter: the broker's own strip (Task 6) is the fence there; say so in a template comment. Create `charts/agent-factory/templates/mcp-direct-netpol.yaml` by copying the structure of `charts/agent-factory/templates/web-proxy-netpol.yaml` (read it first: it renders a NetworkPolicy from `expose.networkPolicy.from` on port 4180 at `:32-35` and a CiliumNetworkPolicy from `expose.networkPolicy.cilium.fromEntities` at `:75-78`, each under the chart's network mode switch), with these differences only: name `room-broker-from-gateway`, `podSelector`/`endpointSelector` on `app.kubernetes.io/name: room-broker`, port `8080`, ingress only, and the whole file under `{{- if $direct }}` computed as above. The precedent for a second policy on the broker is `charts/maku-slack/templates/networkpolicy.yaml:73-88`. In `afumbrella.exposeErrors` (`_helpers.tpl:460-505`) add one failure: direct on with `expose.mode: none` and `webProxy.enabled` is allowed (the operator fronts the broker themselves), but direct on with `maku.broker.human.mode: local` fails the render with `maku.broker.human.mcp.direct needs mode oidc`. In `values.yaml`, extend the `expose` comment (`:208-209`): "with `maku.broker.human.mcp.direct.enabled`, `/mcp` and `/.well-known/oauth-protected-resource[/mcp]` bypass the web front door".

**The factory accepts the same client.** The broker forwards the caller's token to the factory (`p.AccessToken`), and the factory admits only the clients of `api.clientIDFiles` (`internal/factory/config/config.go:1163`, read in `internal/app/factory.go:635-637`). Slice 4's `start`, `answer` and `cancel` need it. Find where the umbrella fills that list (`grep -rn 'clientIDFiles' charts/`), and append the MCP client's id file beside the CLI's when the direct connection is on, with one `render.sh` assertion that the factory config's `api.clientIDFiles` holds three paths then and two otherwise.

- [ ] **Step 5: Run to pass, regenerate goldens only if they moved.**

```bash
bash charts/maku/tests/render.sh && bash charts/agent-factory/tests/render.sh && bash charts/agent-factory/tests/expose.sh && bash charts/agent-factory/tests/schema.sh
git status --short charts/
```

Expected: every script exits 0, and no golden under `charts/*/tests/golden/` changed (the setting is off in each input). If one did, the default render moved: find why before running `UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh`.

- [ ] **Step 6: Commit.**

```bash
git add charts internal/install website/content/docs/install/install-secrets.md
git commit -m "feat(charts): route /mcp and its OAuth metadata straight to the broker"
```

---

## Task 9: The web UI's "add this server" command, per coding agent

**Files:**
- Modify: `internal/humanapi/rooms.go` (`writeSetup`, the answer struct), `internal/humanapi/rooms_test.go` (append)
- Modify: `web/src/view.ts` (`setupSteps`' parameter type, a new `agentSteps`, `cliSetup`'s render), `web/test/cli-setup.test.ts` (append)
- Rebuild: `internal/humanapi/ui/dist/**`

**Interfaces:**
- Produces: `GET /api/roomctl` and `GET /.well-known/maku` gain `mcpURL` and `mcpClientID` (both omitted while the direct connection is off).

Use the commands Task 1 recorded. If the spike said "no" for a client, leave its step out here and in the test. The commands below are the candidates of Task 1.

- [ ] **Step 1: Write the failing tests.** Append to `internal/humanapi/rooms_test.go`:

```go
// The direct connection's two values ride the setup answer, and only while it is on.
func TestSetupNamesTheDirectConnection(t *testing.T) {
	on := setup(t, mcpDirectOn)
	for _, path := range []string{"/api/roomctl", "/.well-known/maku"} {
		_, _, body := getPath(t, on, path, header("dev"))
		var got struct{ MCPURL, MCPClientID string }
		if json.Unmarshal([]byte(body), &got) != nil || got.MCPURL != publicMCP+"/mcp" || got.MCPClientID != "maku-mcp" {
			t.Fatalf("%s: %s", path, body)
		}
	}
	if _, _, body := getPath(t, setup(t, mcpOn), "/api/roomctl", header("dev")); strings.Contains(body, "mcpURL") || strings.Contains(body, "mcpClientID") {
		t.Fatalf("off: %s", body)
	}
}
```

Append to `web/test/cli-setup.test.ts`, inside `describe("the CLI setup fold", …)`:

```ts
  it("shows one command per coding agent when the broker serves the direct connection", async () => {
    const { titles, code } = await open({ ...oidc, mcpURL: "https://rooms.priv.example/mcp", mcpClientID: "7788@agents" });
    expect(titles.slice(0, 2)).toEqual(["Claude Code, no install", "OpenCode, no install"]);
    expect(code[0]).toBe("claude mcp add --transport http --client-id 7788@agents --callback-port 8976 maku https://rooms.priv.example/mcp \\\n  && claude mcp login maku");
    expect(code[1]).toContain(`"client_id": "7788@agents"`);
    expect(code[1]).toContain(`"url": "https://rooms.priv.example/mcp"`);
    expect(titles.slice(2)).toEqual(["Install", "Point it at this broker", "Sign in"]);
  });

  it("shows no direct command when the broker does not serve it", async () => {
    const { titles } = await open(oidc);
    expect(titles).toEqual(["Install", "Point it at this broker", "Sign in"]);
  });
```

- [ ] **Step 2: Run and see them fail.**

```bash
go test ./internal/humanapi -run TestSetupNamesTheDirectConnection -race -count=1
(cd web && npx vitest run test/cli-setup.test.ts)
```

Expected: Go, `MCPURL` empty; vitest, the titles lack the two agent steps.

- [ ] **Step 3: Implement.** In `writeSetup`, add two fields at the end of the anonymous struct and two values at the end of its literal:

```go
		// MCPURL and MCPClientID are the direct connection's (human.mcp.direct): the URL and the one
		// client id a coding agent is given. Both absent while it is off.
		MCPURL      string `json:"mcpURL,omitempty"`
		MCPClientID string `json:"mcpClientID,omitempty"`
```

with, before the `writeJSON` call, `mcpURL, mcpID := "", s.mcpClient(); if mcpID != "" { mcpURL = s.mcpResource() }` and `mcpURL, mcpID` appended to the literal. Both are public by design, like the CLI's client id.

In `web/src/view.ts`, widen `setupSteps`' parameter type with `mcpURL?: string; mcpClientID?: string`, and add above it:

```ts
// agentSteps is one step per coding agent that connects with no maku binary: the broker's /mcp URL
// and its one public client id. Empty unless the broker serves the direct connection.
function agentSteps(c: { mcpURL?: string; mcpClientID?: string }): SetupStep[] {
  if (!c.mcpURL || !c.mcpClientID) return [];
  const opencode = JSON.stringify({ mcp: { servers: { maku: { type: "remote", url: c.mcpURL,
    oauth: { client_id: c.mcpClientID, callback_port: 8976, redirect_uri: "http://127.0.0.1:8976/callback" } } } } }, null, 2);
  return [
    { title: "Claude Code, no install",
      code: `claude mcp add --transport http --client-id ${c.mcpClientID} --callback-port 8976 maku ${c.mcpURL} \\\n  && claude mcp login maku`,
      after: ["Your browser opens to sign in. Approvals stay on this page."] },
    { title: "OpenCode, no install", code: opencode,
      before: ["Merge into opencode.jsonc, then run ", { code: "opencode mcp auth maku" }] },
  ];
}
```

Check `SetupStep`'s `before`/`after` element type at `view.ts:773` and match it (the existing steps mix strings and `{ code }` objects). In `setupSteps`, prefix both OIDC returns' arrays with `...agentSteps(c)`; when `!c.clientID` and `agentSteps(c)` is not empty, return `agentSteps(c)` instead of `undefined` (a broker may serve the direct connection with no `maku` client). The local-mode return is unchanged. The client id and URL come from the broker's config, not from a user: they are rendered as text (`textContent`), as the existing steps are; add nothing that sets `innerHTML`.

- [ ] **Step 4: Run to pass and rebuild the bundle.**

```bash
go test ./internal/humanapi -run 'TestSetup|TestRoomctlSetup|TestWellKnown' -race -count=1
task ui:test && task ui:build && git status --short internal/humanapi/ui/dist
```

Expected: tests pass; the bundle shows as modified.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/rooms.go internal/humanapi/rooms_test.go web/src/view.ts web/test/cli-setup.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): show the command that adds the broker to a coding agent"
```

---

## Task 10: Docs, then the gate

**Files:**
- Modify: `website/content/docs/reference/config.md` (the broker table, after the `human.mcp` row at `:354`)
- Modify: `website/content/docs/install/identity.md` (`### The broker: \`human\`` at `:54`, `### The maku chart: \`broker.oidc\`` at `:85`, `## The IdPs` at `:210`)
- Modify: `website/content/docs/install/exposure.md` (`## What must be public` at `:14`, `## The routes` at `:99`)
- Modify: `website/content/docs/reference/api.md` (`### Authentication` at `:44`, `` ### `POST /mcp` `` at `:852`)
- Modify: `website/content/docs/use/cli.md` (`## The MCP server` at `:195`)

Follow the site's style: written for a reader who was not there, no design id, no cluster name, no status word.

- [ ] **Step 1: Write the pages.** Each addition, in one paragraph or one table row:

| Page | Add |
|---|---|
| `reference/config.md` | Row `human.mcp.direct`: "`{enabled, clientIDFile}`: let a coding agent connect to `/mcp` with no `maku` binary. On, `/mcp` also accepts the access tokens of the client whose id is in `clientIDFile`, serves `GET /.well-known/oauth-protected-resource` and answers an unauthenticated call with `401` and a `WWW-Authenticate` challenge. Needs `human.mcp.enabled` and token use `access`. Off by default." |
| `install/identity.md` | A fourth client: public, authorization code with PKCE, no secret, redirect URIs `http://localhost:8976/callback` and `http://127.0.0.1:8976/callback`, JWT access tokens, in the same project as the other two; its id under the Secret key `mcp-client-id`; why it is its own client (its tokens approve nothing, see below). One line per IdP in `## The IdPs`, from Task 1's record. |
| `install/exposure.md` | In the routes table: with the direct connection on, `/mcp` and `/.well-known/oauth-protected-resource[/mcp]` go to `room-broker:8080`, not the web front door, with a 60 s request timeout; the gateway must be allowed to reach the broker (`expose.networkPolicy`). A mermaid diagram of the two rules, the spec's reduced to route, front door and broker. |
| `reference/api.md` | Under Authentication: the two metadata paths and their JSON; the `401` challenge, verbatim. Under `POST /mcp`: the clients it accepts. A new short section "What a direct-connection token cannot do": the table of approval routes above, each answering `403 mcp_no_approval`, counted in `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}`. |
| `use/cli.md` | Under "The MCP server": the two commands of Task 9, and that the room list's setup fold shows them filled in. Keep the existing `maku mcp` instructions: the relay stays for clients that cannot sign in directly. |

- [ ] **Step 2: Check the docs.**

```bash
task docs && task names
```

Expected: both exit 0. A failure names the line: a design id in prose, a dead anchor, or the word the name check refuses.

- [ ] **Step 3: Commit.**

```bash
git add website/content/docs
git commit -m "docs: document the direct MCP connection's sign-in"
```

- [ ] **Step 4: Run the gate.**

```bash
task check
```

Expected: exit 0. Do not claim the slice done without it. If `chart:check` reports a diff in `_seams.tpl`, `install-secrets.md` or `internal/install/schema`, Task 8's `task chart:seams && task install:schemas` output was not committed.

- [ ] **Step 5: Prove the slice (k3d, with a human).** `task chart:expose:k3d` brings up the expose leg with the stub IdP, which accepts any `client_id`. Add to its values `maku.broker.human.mcp.direct.enabled: true` (the leg's `identity-values.yaml` uses `tokenUse: id`; switch that run to `tokenUse: access` with an `audience`, or the config load refuses the setting, by Task 2). Then, with no `maku` on `PATH`: run Task 9's Claude Code command against the leg's hostname, sign in, and `claude mcp list` shows the server connected and its tools. Record the commands and their output in the pull request; the full acceptance runbook is slice 4's.

---

## Self-review

| Spec requirement | Task |
|---|---|
| Spike, three questions, answers recorded in the spec | 1 |
| `human.mcp.direct.enabled`, default false; off, metadata 404 and `/mcp` as today | 2, 4, 5, 6 (each test has an "off" case) |
| `/mcp` accepts `maku`'s client or `maku-mcp`'s; the web client's tokens still refused | 3, 4 |
| Group membership and the active-user check apply as today | 4 (the same `s.principal`; "not in an agents group" case) |
| `GET /.well-known/oauth-protected-resource` and the path-suffixed form, no authentication | 5 |
| `401` with `WWW-Authenticate: Bearer resource_metadata="…"` | 5 |
| Approval routes refuse the client, `403 mcp_no_approval`, counted; a test calls every one | 7 |
| No forwarded identity header read on the bypassed path; a test sends each | 3 (authenticator), 6 (handler) |
| The audience check exact and single; a token for another resource refused | 3 ("a token for another resource") |
| Rate limits per principal; the broker's per-call bound tested | 6 (`s.mcpAllow(p.ID)` is untouched; the bound's test) |
| Charts: the client, the second route rule | 8 (deviation 1) |
| Web UI: per agent, the one command | 9 |

Names used across tasks: `MCPDirect` (config type, Task 2; server field, Task 4), `MCPClient`, `mcpClient()`, `isMCPClient`, `mcpAdmits`, `mcpResource`, `mcpScopes`, `mcpChallenge`, `mcpForwardedHeaders`, `stripForwarded`, `reasonMCPNoApproval`, `noMCPApproval`; test helpers `mcpDirectOn`, `viaMCP`, `getPath`, `publicMCP`.
