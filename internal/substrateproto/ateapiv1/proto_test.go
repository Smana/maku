// SPDX-License-Identifier: Apache-2.0

package ateapiv1

import "testing"

func TestControlServiceWireContract(t *testing.T) {
	if got, want := Control_ServiceDesc.ServiceName, "substrate.ateapi.v1.Control"; got != want {
		t.Fatalf("ServiceName = %q, want %q", got, want)
	}
	methods := map[string]bool{}
	for _, m := range Control_ServiceDesc.Methods {
		methods[m.MethodName] = true
	}
	for _, want := range []string{
		"GetAtespace", "ListWorkers",
		"CreateActorTemplate", "GetActorTemplate", "ListActorTemplates",
		"CreateActor", "GetActor", "ListActors", "ResumeActor", "SuspendActor", "DeleteActor",
		"CreateActorEgressPolicy", "UpdateActorEgressPolicy", "DeleteActorEgressPolicy",
		"CreateTag", "GetTag", "ListTags", "DeleteTag",
	} {
		if !methods[want] {
			t.Errorf("missing RPC %q in Control_ServiceDesc", want)
		}
	}
}
