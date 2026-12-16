// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"testing"

	"golang.org/x/oauth2"
)

// The sign-in link is the issuer's complete one, which carries the code, when it gives one; else
// its plain one: RFC 8628 3.2 makes verification_uri_complete optional.
func TestDeviceGrantLink(t *testing.T) {
	for name, c := range map[string]struct {
		da       oauth2.DeviceAuthResponse
		link     string
		complete bool
	}{
		"a link that carries the code": {oauth2.DeviceAuthResponse{VerificationURI: "https://idp.example/device",
			VerificationURIComplete: "https://idp.example/device?user_code=WXYZ"}, "https://idp.example/device?user_code=WXYZ", true},
		"a link without it": {oauth2.DeviceAuthResponse{VerificationURI: "https://idp.example/device"}, "https://idp.example/device", false},
	} {
		t.Run(name, func(t *testing.T) {
			g := &deviceGrant{da: &c.da}
			if link, complete := g.link(); link != c.link || complete != c.complete {
				t.Fatalf("link %q, complete %v", link, complete)
			}
		})
	}
}
