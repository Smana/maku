// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/wire"
)

func decodeRepoBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := decodeStrict(r.Body, v)
	if err == nil {
		return true
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		fail(w, http.StatusRequestEntityTooLarge, wire.ReasonBadMessage)
		return false
	}
	fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
	return false
}

func validRepo(repo string) bool {
	return len(repo) <= 140 && handoffRepositoryRE.MatchString(repo)
}
