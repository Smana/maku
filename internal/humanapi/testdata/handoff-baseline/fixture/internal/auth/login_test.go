// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"testing"
	"time"
)

func TestLoginExpires(t *testing.T) {
	s := Login("ana", 50*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if s.Valid() {
		t.Fatal("the session is still valid")
	}
}
