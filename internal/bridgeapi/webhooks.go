// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"net/http"

	"github.com/Smana/maku/internal/wire"
)

// webhookSubscribers: GET /v1/webhooks, OutputClient only (the factory): the configured webhook
// subscribers, for the factory's verification preflight (maku#886). Never a URL or a secret's path.
func (s *Server) webhookSubscribers(w http.ResponseWriter, r *http.Request) {
	_, release, ok := s.outputCaller(w, r, true)
	if !ok {
		return
	}
	defer release()
	subs := s.WebhookSubscribers
	if subs == nil {
		subs = []wire.WebhookSubscriber{}
	}
	reply(w, http.StatusOK, map[string][]wire.WebhookSubscriber{"subscribers": subs})
}
