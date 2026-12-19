// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"time"

	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/store"
)

// Tier-1 intent_classify was retired in Slack v6 (D7): filed threads are silent unless @maku is
// mentioned or an interactive button/modal is submitted. The exported types below remain for one
// release cycle so external callers and Server.Intents compile cleanly, while /mcp never lists or
// invokes intent_classify and no model gateway call is ever made.

// IntentModel was the retired Tier-1 classifier's model interface; *intent.Model implements it.
type IntentModel interface {
	Classify(ctx context.Context, reply, phase string) ([]byte, intent.Usage, error)
}

// IntentSamples was the retired Tier-1 classifier's opt-in sample store; *store.Store implements it.
type IntentSamples interface {
	InsertIntentSample(ctx context.Context, in store.IntentSample, retentionDays int) (int64, error)
}

// IntentClassifier is kept for backward compatibility (D7); Server.Intents is never wired or listed
// on /mcp.
type IntentClassifier struct {
	Principal      string
	TeamID         string
	Model          IntentModel
	Alias          string
	Links          SlackLinkFinder
	Samples        IntentSamples
	Redactor       Redactor
	MinConfidence  float64
	ConfirmTTL     time.Duration
	MaxInputChars  int
	DailyCalls     int
	PerUserPerHour int
	RetentionDays  int
	Mode           string
	Internal       IntentModel
	Now            func() time.Time
}
