// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"strings"
	"testing"
)

func TestIssueName(t *testing.T) {
	for repository, want := range map[string]string{"acme/web": "web#19", "Acme/platform": "platform#19", "octo/lib": "octo/lib#19", "": "#19"} {
		if got := IssueName("acme/platform", repository, 19); got != want {
			t.Errorf("%q: got %q, want %q", repository, got, want)
		}
	}
}

func TestAndList(t *testing.T) {
	for names, want := range map[string]string{"": "", "a": "a", "a b": "a and b", "a b c": "a, b and c"} {
		if got := AndList(strings.Fields(names)); got != want {
			t.Errorf("%q: got %q, want %q", names, got, want)
		}
	}
}
