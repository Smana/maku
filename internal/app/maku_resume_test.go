// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/maku"
)

func TestMakuResumeRequiresLocalAndRejectsUnknownAgent(t *testing.T) {
	var out, errBuf bytes.Buffer
	r := Maku{Out: &out, Err: &errBuf}

	if err := r.resume(t.Context(), maku.Client{}, []string{"26zfnuxm"}); err == nil || !strings.Contains(err.Error(), "--local") {
		t.Fatalf("missing --local: err = %v", err)
	}
	if err := r.resume(t.Context(), maku.Client{}, []string{"--local", "--agent", "vim", "26zfnuxm"}); err == nil || !strings.Contains(err.Error(), "unsupported --agent") {
		t.Fatalf("unknown --agent: err = %v", err)
	}
}
