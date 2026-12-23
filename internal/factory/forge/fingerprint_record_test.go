// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"os"
	"testing"
)

// scripts/public-record.py names a change as Fingerprint does: scripts/public-record_test.sh reads the same
// files and expects the same name.
func TestThePublicRecordNamesAChangeAlike(t *testing.T) {
	b, err := os.ReadFile("../../../scripts/testdata/fingerprint.json")
	if err != nil {
		t.Fatal(err)
	}
	var listed []struct {
		Filename, Status, Patch string
		Previous                string `json:"previous_filename"`
	}
	if err := json.Unmarshal(b, &listed); err != nil {
		t.Fatal(err)
	}
	var fs []FilePatch
	for _, f := range listed {
		fs = append(fs, FilePatch{Path: f.Filename, Previous: f.Previous, Status: f.Status, Patch: f.Patch})
	}
	if got := Fingerprint(fs); got != "0a3783826edce1e3eb62167e60437364" {
		t.Fatal(got)
	}
}
