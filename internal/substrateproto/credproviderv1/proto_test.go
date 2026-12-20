// SPDX-License-Identifier: Apache-2.0

package credproviderv1

import "testing"

func TestServiceWireContract(t *testing.T) {
	if got, want := CredentialProvider_ServiceDesc.ServiceName, "substrate.credprovider.v1.CredentialProvider"; got != want {
		t.Fatalf("ServiceName = %q, want %q", got, want)
	}
	var found bool
	for _, m := range CredentialProvider_ServiceDesc.Methods {
		if m.MethodName == "FetchSecret" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("missing FetchSecret method in CredentialProvider_ServiceDesc")
	}
}
