// SPDX-License-Identifier: Apache-2.0

// Command loadconfig loads each file through a component's real config loader:
// `loadconfig broker|broker-parity|slack-app|broker-roomtools-on|broker-roomtools-off|broker-roomtools-tokenreview|broker-tracing|broker-slackintents|broker-planner-gateway|broker-slackintents-gateway|run-controller|run-controller-gateway|run-controller-tracing|run-controller-cluster-tools FILE...`. render.sh feeds
// it the chart's rendered config.yaml, so a template edit the component would refuse — or a roomTools
// switch that disagrees with the values — fails chart:check, not a rollout.
package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/chat/slack"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/runctl"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: loadconfig broker|broker-parity|slack-app|broker-roomtools-on|broker-roomtools-off|broker-roomtools-tokenreview|broker-tracing|broker-slackintents|broker-planner-gateway|broker-slackintents-gateway|run-controller|run-controller-gateway|run-controller-tracing|run-controller-cluster-tools FILE...")
		os.Exit(2)
	}
	var load func(string) error
	switch os.Args[1] {
	case "broker":
		load = func(p string) error { _, err := config.Load(p); return err }
	case "broker-roomtools-on", "broker-roomtools-off":
		// The :8090 listener is the config's switch (I8): the rendered block must decode to what the
		// values say, not merely load.
		want := os.Args[1] == "broker-roomtools-on"
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if got := c.RoomToolsEnabled(); got != want {
				return fmt.Errorf("roomTools enabled = %v, want %v", got, want)
			}
			return nil
		}
	case "broker-roomtools-tokenreview":
		// Task 6: :8090 on, verifying the runs' own tokens.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if !c.RoomToolsEnabled() || c.RoomToolsAuth() != config.RoomToolsAuthTokenReview {
				return fmt.Errorf("roomTools enabled %v auth %q, want true and tokenreview", c.RoomToolsEnabled(), c.RoomToolsAuth())
			}
			return nil
		}
	case "broker-knowledge":
		// roomTools.knowledge (EX11): the rendered block decodes strictly and serves both tools to triagers.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if k := c.Knowledge(); k.URL == "" || len(k.Tools) != 2 || len(k.Roles) != 1 || k.Roles[0] != "triager" {
				return fmt.Errorf("knowledge %+v, want the URL, both tools and the triager", k)
			}
			return nil
		}
	case "broker-tracing":
		// broker.tracing: the rendered block decodes strictly to the collector's host:port.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if c.Tracing.OTLPEndpoint != "collector.obs.svc.corp.local:4317" {
				return fmt.Errorf("tracing.otlpEndpoint %q, want the rendered endpoint", c.Tracing.OTLPEndpoint)
			}
			return nil
		}
	case "slack-app":
		// charts/maku-slack (v4 step 6, Task 14): the App's own loader, strict, defaulted, validated.
		load = func(p string) error { _, err := slack.LoadConfig(p); return err }
	case "broker-parity":
		// v4 step 6 Task 13 (EX9): cloud-native-ref's webhooks, suspend, policyManagement and
		// coordination, rendered from values, decode strictly and keep their meaning.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if len(c.Webhooks) != 3 || c.Webhooks[0].SecretFile != "/etc/room-broker/webhooks/slack-app/signing-key" || c.Webhooks[0].Generation != 1 {
				return fmt.Errorf("webhooks %+v, want three, slack-app's key at its mount", c.Webhooks)
			}
			if !c.Suspend.Enabled || !c.PolicyManagement.Manages() || c.Coordination.Mode != "off" || c.Coordination.MaxChildren != 2 {
				return fmt.Errorf("suspend %+v, policyManagement %+v, coordination %+v", c.Suspend, c.PolicyManagement, c.Coordination)
			}
			return nil
		}
	case "broker-slackintents":
		// human.slackIntents is the classifier's switch: the rendered block must decode to an on switch.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if _, on := c.SlackIntents(); !on {
				return fmt.Errorf("slackIntents is off, want on")
			}
			return nil
		}
	case "broker-slackacts":
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if c.Human.SlackStop == nil || c.Human.SlackRetry == nil || c.Human.SlackAnswer == nil {
				return fmt.Errorf("slackStop=%+v slackRetry=%+v slackAnswer=%+v, want all on", c.Human.SlackStop, c.Human.SlackRetry, c.Human.SlackAnswer)
			}
			return nil
		}
	case "broker-planner-gateway", "broker-slackintents-gateway":
		// broker.modelGateway (GW8): the derived route and token file decode to the clients listener's
		// planner route (and, with slackIntents, the classifier's) and the projected token.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if err := gatewayRoute("human.intake.plan", c.Human.Intake.Plan.URL, c.Human.Intake.Plan.APIKeyFile, "planner"); err != nil {
				return err
			}
			if os.Args[1] == "broker-planner-gateway" {
				return nil
			}
			si, on := c.SlackIntents()
			if !on {
				return fmt.Errorf("slackIntents is off, want on")
			}
			return gatewayRoute("human.slackIntents", si.URL, si.APIKeyFile, "classifier")
		}
	case "broker-chat-socket":
		// Consolidated human.chat in Socket Mode: enabled, socket transport, no signing secret, no
		// chat_unsigned_deputy and no deprecation warning.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			s := c.Human.Chat.Providers.Slack
			if s == nil || !s.Enabled || c.ChatSynthesized() {
				return fmt.Errorf("chat.providers.slack = %+v (synthesized=%v), want native enabled", s, c.ChatSynthesized())
			}
			if s.Transport != config.ChatTransportSocket || s.SigningSecretFile != "" {
				return fmt.Errorf("transport=%q signingSecretFile=%q, want socket and empty", s.Transport, s.SigningSecretFile)
			}
			if slices.Contains(c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy) {
				return fmt.Errorf("effective unsafe %v unexpectedly contains %s", c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy)
			}
			if len(c.Warnings) != 0 {
				return fmt.Errorf("unexpected warnings: %v", c.Warnings)
			}
			return nil
		}
	case "broker-chat-events":
		// Consolidated human.chat in Events API mode: signingSecretFile set under /etc/room-broker/chat-slack/.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			s := c.Human.Chat.Providers.Slack
			if s == nil || !s.Enabled || c.ChatSynthesized() {
				return fmt.Errorf("chat.providers.slack = %+v (synthesized=%v), want native enabled", s, c.ChatSynthesized())
			}
			if s.Transport != config.ChatTransportEvents || !strings.HasPrefix(s.SigningSecretFile, "/etc/room-broker/chat-slack/") {
				return fmt.Errorf("transport=%q signingSecretFile=%q, want events and /etc/room-broker/chat-slack/*", s.Transport, s.SigningSecretFile)
			}
			if slices.Contains(c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy) {
				return fmt.Errorf("effective unsafe %v unexpectedly contains %s", c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy)
			}
			return nil
		}
	case "broker-chat-unsigned":
		// Socket Mode + allowUnsignedDecisions: true derives chat_unsigned_deputy in EffectiveUnsafe()
		// without Helm emitting it in install.unsafe.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			s := c.Human.Chat.Providers.Slack
			if s == nil || !s.Enabled || s.Transport != config.ChatTransportSocket || !s.AllowUnsignedDecisions {
				return fmt.Errorf("chat.providers.slack = %+v, want socket with allowUnsignedDecisions", s)
			}
			if slices.Contains(c.Install.Unsafe, config.UnsafeChatUnsignedDeputy) {
				return fmt.Errorf("install.unsafe %v must not contain %s (broker derives it)", c.Install.Unsafe, config.UnsafeChatUnsignedDeputy)
			}
			if !slices.Contains(c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy) {
				return fmt.Errorf("EffectiveUnsafe %v missing %s", c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy)
			}
			return nil
		}
	case "broker-chat-legacy":
		// Legacy human.slack* alone: loads with deprecation warning, synthesized socket provider, no chat_unsigned_deputy.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			s := c.Human.Chat.Providers.Slack
			if !c.ChatSynthesized() || s == nil || s.Transport != config.ChatTransportSocket {
				return fmt.Errorf("synthesized=%v slack=%+v, want synthesized socket provider", c.ChatSynthesized(), s)
			}
			if slices.Contains(c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy) {
				return fmt.Errorf("EffectiveUnsafe %v unexpectedly contains %s", c.EffectiveUnsafe(), config.UnsafeChatUnsignedDeputy)
			}
			if len(c.Warnings) == 0 || !strings.Contains(strings.ToLower(c.Warnings[0]), "deprecated") {
				return fmt.Errorf("warnings = %v, want deprecation warning", c.Warnings)
			}
			return nil
		}
	case "broker-chat-intents-gateway":
		// Consolidated human.chat.intents wired to modelGateway (both public and internal classifier),
		// with mode normalized to "on".
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			ci, on := c.ChatIntents()
			if !on {
				return fmt.Errorf("human.chat.intents is off, want on")
			}
			if ci.Mode != config.ChatIntentsOn {
				return fmt.Errorf("human.chat.intents.mode = %q, want %q", ci.Mode, config.ChatIntentsOn)
			}
			if err := gatewayRoute("human.chat.intents", ci.URL, ci.APIKeyFile, "classifier"); err != nil {
				return err
			}
			return gatewayRoute("human.chat.intents.internal", ci.InternalURL, ci.InternalAPIKeyFile, "classifier-internal")
		}
	case "broker-chat-intents-mode-on":
		// Bare mode=on (or YAML 1.1 boolean on) still loads as "on".
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			ci, on := c.ChatIntents()
			if !on || ci.Mode != config.ChatIntentsOn {
				return fmt.Errorf("chatIntents on=%v mode=%q, want on and %q", on, ci.Mode, config.ChatIntentsOn)
			}
			return nil
		}
	case "run-controller":
		load = func(p string) error { _, err := runctl.LoadConfig(p); return err }
	case "run-controller-gateway":
		// v4 step 4: runController.model.mode gateway must decode to the gateway mode, with no model Secret.
		load = func(p string) error {
			c, err := runctl.LoadConfig(p)
			if err != nil {
				return err
			}
			if !c.Gateway() || c.ModelSecret != "" || len(c.Model.Gateway.PodLabels) == 0 {
				return fmt.Errorf("model.mode %q modelSecret %q podLabels %v, want gateway, none and non-empty podLabels", c.Model.Mode, c.ModelSecret, c.Model.Gateway.PodLabels)
			}
			return nil
		}
	case "run-controller-tracing":
		// v4 step 6 (D21): runController.tracing must decode to the endpoint and the collector selector.
		load = func(p string) error {
			c, err := runctl.LoadConfig(p)
			if err != nil {
				return err
			}
			if c.Tracing.OTLPEndpoint == "" || c.Tracing.Collector.Namespace == "" || len(c.Tracing.Collector.Labels) == 0 {
				return fmt.Errorf("tracing %+v, want an endpoint and a collector selector", c.Tracing)
			}
			return nil
		}
	case "run-controller-cluster-tools":
		load = func(p string) error {
			c, err := runctl.LoadConfig(p)
			if err != nil {
				return err
			}
			ct := c.ClusterTools
			if ct.URL == "" || !slices.Contains(ct.Roles, "triager") || !slices.Contains(ct.Classes, "internal") || len(ct.ReadOnlyTools) == 0 {
				return fmt.Errorf("clusterTools %+v, want a url, role triager, class internal and read-only tools", ct)
			}
			return nil
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown component %q\n", os.Args[1])
		os.Exit(2)
	}
	failed := false
	for _, p := range os.Args[2:] {
		if err := load(p); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %s config %s: %v\n", os.Args[1], p, err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

// gatewayRoute checks one client's derived keys: the clients listener's /clients/<client>/v1 route
// and the projected token's file.
func gatewayRoute(key, url, keyFile, client string) error {
	if !strings.HasPrefix(url, "http://") || !strings.HasSuffix(url, "/clients/"+client+"/v1") {
		return fmt.Errorf("%s.url %q is not the gateway's /clients/%s/v1 route", key, url, client)
	}
	if want := "/var/run/secrets/maku/model-gateway/" + client; keyFile != want {
		return fmt.Errorf("%s.apiKeyFile %q, want %q", key, keyFile, want)
	}
	return nil
}
