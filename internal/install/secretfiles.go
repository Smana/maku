// SPDX-License-Identifier: Apache-2.0

package install

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// secretManifest is one Secret, its keys in order; an empty value is one the user fills.
type secretManifest struct {
	name    string
	comment string
	keys    []kv
}

type kv struct{ k, v string }

func (s secretManifest) render(ns string) string {
	var b strings.Builder
	if s.comment != "" {
		for _, l := range strings.Split(s.comment, "\n") {
			b.WriteString("# " + l + "\n")
		}
	}
	fmt.Fprintf(&b, "apiVersion: v1\nkind: Secret\nmetadata:\n  name: %s\n  namespace: %s\ntype: Opaque\nstringData:\n", s.name, ns)
	for _, e := range s.keys {
		if strings.Contains(e.v, "\n") {
			fmt.Fprintf(&b, "  %s: |\n", e.k)
			for _, l := range strings.Split(strings.TrimRight(e.v, "\n"), "\n") {
				b.WriteString("    " + l + "\n")
			}
			continue
		}
		fmt.Fprintf(&b, "  %s: %s\n", e.k, strconv.Quote(e.v))
	}
	return b.String()
}

func join(ns string, ms ...secretManifest) []byte {
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m.render(ns)
	}
	return []byte(strings.Join(parts, "---\n"))
}

// secretFiles is secrets/ (R3): what the wizard generated (the Apps' keys and OAuth client, the
// cookie and webhook keys), the client ids, and, unless ExternalSecrets deliver them, templates with
// empty keys for what it never asks: the DSNs, the provider's key, the IdP's client secret, Slack's.
func secretFiles(in Inputs) map[string][]byte {
	a := in.Answers
	ns := in.ns()
	out := map[string][]byte{}
	if in.Agents.Created() {
		out["agents-app.yaml"] = join(ns, secretManifest{name: in.agentsSecret(), comment: "The agents App (" + in.Agents.Slug + "): it mints each run's token (D10, D12).",
			keys: []kv{{"app_id", strconv.FormatInt(in.Agents.ID, 10)}, {"private_key", in.Agents.PEM.Reveal()}}})
	}
	link := secretManifest{name: secretGitHubLink, comment: "The factory App's OAuth client: the GitHub account link (R5, https://maku.build/docs/install/github-link/).",
		keys: []kv{{"client_id", in.Factory.ClientID}, {"client_secret", in.Factory.ClientSecret.Reveal()}}}
	if in.Factory.Created() {
		out["factory-app.yaml"] = join(ns, secretManifest{name: in.factorySecret(), comment: "The factory App (" + in.Factory.Slug + "), the merger folded in.",
			keys: []kv{{"app_id", strconv.FormatInt(in.Factory.ID, 10)}, {"private_key", in.Factory.PEM.Reveal()}}}, link)
	} else {
		link.comment += "\nFill client_id and client_secret from the factory App's settings page."
		out["templates/github-link.yaml"] = join(ns, link)
	}
	out["web-proxy.yaml"] = join(ns, secretManifest{name: secretWebProxy,
		comment: "The web front door (oauth2-proxy). Fill client-secret: the web client's secret at your issuer.",
		keys:    []kv{{"client-id", a.String("identity.webClientID")}, {"client-secret", ""}, {"cookie-secret", in.CookieSecret}}})
	brokerIDs := []kv{{"web-client-id", a.String("identity.webClientID")}, {"cli-client-id", a.String("identity.cliClientID")}}
	if a.Bool("slack.enabled") {
		brokerIDs = append(brokerIDs, kv{"slack-app-client-id", a.String("slack.clientID")})
	}
	factoryIDs := []kv{{"web-client-id", a.String("identity.webClientID")}, {"cli-client-id", a.String("identity.cliClientID")}}
	sponsored := []kv{{"slack-app-client-id", a.String("slack.clientID")}}
	if p := a.String("identity.projectID"); p != "" {
		brokerIDs = append(brokerIDs, kv{"project-id", p})
		factoryIDs = append(factoryIDs, kv{"project-id", p})
		sponsored = append(sponsored, kv{"project-id", p})
	}
	ids := []secretManifest{
		{name: secretBrokerOIDC, comment: "The client ids the broker admits (ids, not secrets).", keys: brokerIDs},
		{name: secretFactoryOIDC, comment: "The client ids the factory's API admits.", keys: factoryIDs},
	}
	if a.Bool("slack.enabled") {
		ids = append(ids, secretManifest{name: secretSponsored, comment: "The Slack App's client id, which the factory admits as a sponsored principal.",
			keys: sponsored})
		out["slack-webhook.yaml"] = join(ns, secretManifest{name: secretSlackWebhook, comment: "The key the broker signs room events with, and the Slack App verifies.",
			keys: []kv{{"signing-key", in.WebhookKey}}})
	}
	out["client-ids.yaml"] = join(ns, ids...)
	if a.String("secrets.mode") == "eso" {
		return out
	}
	dbMode := defaultStr(a, "database.mode", "external")
	if dbMode != "bundled" {
		sslmode := defaultStr(a, "database.sslmode", "require")
		dbHost := "<host>"
		if dbMode == "cnpg" {
			dbHost = cnpgClusterName + "-rw." + ns + ".svc"
		}
		dsn := func(role, name string) secretManifest {
			query := "sslmode=" + sslmode
			if a.String("database.caSecret") != "" {
				query += "&sslrootcert=/etc/room-broker/db-ca/ca.crt"
			}
			return secretManifest{name: name, comment: fmt.Sprintf("Role %s (https://maku.build/docs/install/database/): postgresql://%s:<password>@%s:5432/rooms?%s", role, role, dbHost, query),
				keys: []kv{{defaultStr(a, "database.key", "uri"), ""}}}
		}
		db := []secretManifest{
			dsn("rooms_broker", defaultStr(a, "database.brokerSecret", "rooms-broker-dsn")),
			dsn("rooms_owner", defaultStr(a, "database.ownerSecret", "rooms-owner-dsn")),
			dsn("rooms_retention", defaultStr(a, "database.retentionSecret", "rooms-retention-dsn")),
		}
		if ca := a.String("database.caSecret"); ca != "" && (dbMode != "cnpg" || ca != cnpgCASecret) {
			db = append(db, secretManifest{name: ca, comment: "The database's CA.", keys: []kv{{"ca.crt", ""}}})
		}
		out["templates/database.yaml"] = join(ns, db...)
	}
	out["templates/model-provider.yaml"] = join(ns, secretManifest{name: defaultStr(a, "models.secret", "model-provider"),
		comment: "The " + defaultStr(a, "models.provider", "anthropic") + " API key the model gateway sends (D7): never a run's.",
		keys:    []kv{{defaultStr(a, "models.key", "apiKey"), ""}}})
	if a.Bool("slack.enabled") {
		appKeys := []kv{{"bot-token", ""}, {"bot-user-id", ""}}
		if slackTransport(a) == "socket" {
			appKeys = append(appKeys, kv{"app-token", ""})
		}
		princKeys := []kv{{"client-id", a.String("slack.clientID")}, {"client-secret", ""}}
		if p := a.String("identity.projectID"); p != "" {
			princKeys = append(princKeys, kv{"project-id", p})
		}
		out["templates/slack.yaml"] = join(ns,
			secretManifest{name: secretSlackApp, comment: "The Slack App's own credentials (https://maku.build/docs/reference/slack/#install); never a signing secret.",
				keys: appKeys},
			secretManifest{name: secretSlackPrinc, comment: "The Slack App's machine client at your issuer (client credentials).",
				keys: princKeys})
		if slackTransport(a) == "events" {
			out["templates/room-broker-chat-slack.yaml"] = join(ns,
				secretManifest{name: secretBrokerSlackSigning, comment: "Slack's signing secret for Events API verification: mounted in maku-broker alone, never in maku-slack.",
					keys: []kv{{"signing-secret", ""}}})
		}
	}
	return out
}

// secretNames is every Secret manifest in t's secrets/, sorted: what the README applies.
func secretNames(t Tree) []string {
	var names []string
	for p := range t {
		if strings.HasPrefix(p, "secrets/") && strings.HasSuffix(p, ".yaml") {
			names = append(names, p)
		}
	}
	sort.Strings(names)
	return names
}

// holdsKeyMaterial reports whether b holds a PEM key, or one of secrets' values: what no file outside
// secrets/ may hold.
func holdsKeyMaterial(b []byte, secrets ...string) bool {
	if bytes.Contains(b, []byte("PRIVATE KEY")) {
		return true
	}
	for _, s := range secrets {
		if s != "" && bytes.Contains(b, []byte(s)) {
			return true
		}
	}
	return false
}

// OutDashSecrets is the Secrets `--out -` leaves to the user: the ones secrets/ would have held.
func OutDashSecrets(a Answers) []string {
	names := []string{secretWebProxy, secretBrokerOIDC, secretFactoryOIDC, secretGitHubLink}
	if a.Bool("slack.enabled") {
		names = append(names, secretSponsored, secretSlackWebhook)
	}
	if a.String("secrets.mode") != "eso" {
		if defaultStr(a, "database.mode", "external") != "bundled" {
			names = append(names, defaultStr(a, "database.brokerSecret", "rooms-broker-dsn"), defaultStr(a, "database.ownerSecret", "rooms-owner-dsn"),
				defaultStr(a, "database.retentionSecret", "rooms-retention-dsn"))
		}
		names = append(names, defaultStr(a, "models.secret", "model-provider"))
		if a.Bool("slack.enabled") {
			names = append(names, secretSlackApp, secretSlackPrinc)
			if slackTransport(a) == "events" {
				names = append(names, secretBrokerSlackSigning)
			}
		}
	}
	return names
}
