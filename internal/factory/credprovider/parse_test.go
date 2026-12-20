// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"errors"
	"testing"
)

func TestParseRequest(t *testing.T) {
	tests := []struct {
		name         string
		uri          string
		spiffeID     string
		providerName string
		trustDomain  string
		namePrefix   string
		want         parsedRequest
		wantErr      error
	}{
		{
			name:       "valid bearer public",
			uri:        "ate-secret://maku-github/abcdefgh/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			want:       parsedRequest{RunID: "abcdefgh", Format: FormatBearer, Atespace: "maku-public"},
		},
		{
			name:       "valid git-basic internal",
			uri:        "ate-secret://maku-github/234567ab/git-basic",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-internal/run-234567ab",
			namePrefix: "run-",
			want:       parsedRequest{RunID: "234567ab", Format: FormatGitBasic, Atespace: "maku-internal"},
		},
		{
			name:         "custom provider name and trust domain",
			uri:          "ate-secret://custom-gh/abcdefgh/bearer",
			spiffeID:     "spiffe://custom.local/ateom-for-actor/space-a/ar-abcdefgh",
			providerName: "custom-gh",
			trustDomain:  "custom.local",
			namePrefix:   "ar-",
			want:         parsedRequest{RunID: "abcdefgh", Format: FormatBearer, Atespace: "space-a"},
		},
		{
			name:       "wrong scheme",
			uri:        "https://maku-github/abcdefgh/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidURI,
		},
		{
			name:       "wrong provider name",
			uri:        "ate-secret://other-provider/abcdefgh/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidURI,
		},
		{
			name:       "unknown format",
			uri:        "ate-secret://maku-github/abcdefgh/token",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidURI,
		},
		{
			name:       "non-base32 runID",
			uri:        "ate-secret://maku-github/0189abcd/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-0189abcd",
			namePrefix: "run-",
			wantErr:    ErrInvalidURI,
		},
		{
			name:       "extra path segments in URI",
			uri:        "ate-secret://maku-github/abcdefgh/bearer/extra",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidURI,
		},
		{
			name:       "wrong SPIFFE trust domain",
			uri:        "ate-secret://maku-github/abcdefgh/bearer",
			spiffeID:   "spiffe://evil.local/ateom-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidSPIFFEID,
		},
		{
			name:       "worker-for-actor refused",
			uri:        "ate-secret://maku-github/abcdefgh/bearer",
			spiffeID:   "spiffe://substrate-actor.local/worker-for-actor/maku-public/run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidSPIFFEID,
		},
		{
			name:       "wrong namePrefix",
			uri:        "ate-secret://maku-github/abcdefgh/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/other-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidSPIFFEID,
		},
		{
			name:       "empty atespace",
			uri:        "ate-secret://maku-github/abcdefgh/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor//run-abcdefgh",
			namePrefix: "run-",
			wantErr:    ErrInvalidSPIFFEID,
		},
		{
			name:       "cross-run mismatch",
			uri:        "ate-secret://maku-github/bbbbbbbb/bearer",
			spiffeID:   "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-aaaaaaaa",
			namePrefix: "run-",
			wantErr:    ErrRunMismatch,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseRequest(tc.uri, tc.spiffeID, tc.providerName, tc.trustDomain, tc.namePrefix)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("parseRequest() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseRequest() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("parseRequest() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
