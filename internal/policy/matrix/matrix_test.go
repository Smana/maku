// SPDX-License-Identifier: Apache-2.0

package matrix

import (
	"fmt"
	"testing"

	"github.com/Smana/maku/internal/envelope"
)

// TestSteerNowMatrix pins every (Kind, Role, WebUI, SignedChat, SystemHolder, Sponsored)
// combination for SteerNow. CLI and MCP bearers (neither WebUI nor SignedChat) are refused
// in every row, as are non-human actors, watchers, sponsored principals, and human-held rooms.
func TestSteerNowMatrix(t *testing.T) {
	kinds := []envelope.ActorKind{envelope.ActorHuman, envelope.ActorAgent, envelope.ActorSystem}
	roles := []Role{None, Watcher, Collaborator, Owner}
	bools := []bool{false, true}

	for _, kind := range kinds {
		for _, role := range roles {
			for _, webUI := range bools {
				for _, signedChat := range bools {
					for _, sysHolder := range bools {
						for _, sponsored := range bools {
							s := Subject{
								Kind:         kind,
								ID:           string(kind) + ":x",
								Role:         role,
								WebUI:        webUI,
								SignedChat:   signedChat,
								SystemHolder: sysHolder,
								Sponsored:    sponsored,
							}
							want := kind == envelope.ActorHuman &&
								!sponsored &&
								role >= Collaborator &&
								sysHolder &&
								(webUI || signedChat)
							name := fmt.Sprintf("%s/role=%d/web=%v/signed=%v/sys=%v/spon=%v",
								kind, role, webUI, signedChat, sysHolder, sponsored)
							t.Run(name, func(t *testing.T) {
								if got := Allowed(s, SteerNow); got != want {
									t.Errorf("Allowed(%+v, SteerNow) = %v, want %v", s, got, want)
								}
							})
						}
					}
				}
			}
		}
	}
}

// TestSteerNowDoesNotWidenUIOnly checks D6: Interrupt and every token move stay web-only,
// even when SignedChat and SystemHolder are set.
func TestSteerNowDoesNotWidenUIOnly(t *testing.T) {
	signed := Subject{
		Kind:         envelope.ActorHuman,
		ID:           "human:o",
		Role:         Owner,
		Approver:     true,
		Driver:       true,
		SignedChat:   true,
		SystemHolder: true,
	}
	for _, a := range []Action{Steer, Interrupt, Decide, DriverRequest, DriverGive, DriverTake, PromoteQueued} {
		if Allowed(signed, a) {
			t.Errorf("SignedChat must not satisfy uiOnly action %s", a)
		}
	}
	if !Allowed(signed, SteerNow) {
		t.Error("SignedChat with Collaborator+ and SystemHolder must allow SteerNow")
	}
}
