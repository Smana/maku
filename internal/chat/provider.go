// SPDX-License-Identifier: Apache-2.0

package chat

import "context"

// Provider is one chat provider as the adapter's flows use it (v5 §6.2, amended by R4 with the reads
// the flows need: Message, ThreadMessages and UserName). A provider maps its own ids, blocks and
// metadata onto these types; Run delivers its events, on either transport, until ctx ends.
type Provider interface {
	// Name is the provider's name as the broker knows it: "slack".
	Name() string
	PostMessage(ctx context.Context, ref ThreadRef, msg Message) (messageID string, err error)
	UpdateMessage(ctx context.Context, ref ThreadRef, messageID string, msg Message) error
	PostEphemeral(ctx context.Context, ref ThreadRef, userID string, text string) error
	// PostCard posts an interactive card in the thread; a Confirm card is never ephemeral.
	PostCard(ctx context.Context, ref ThreadRef, card Card) (messageID string, err error)
	PinMessage(ctx context.Context, ref ThreadRef, messageID string) error
	// Message reads one message of ref's channel, with its metadata.
	Message(ctx context.Context, ref ThreadRef, messageID string) (Message, error)
	// ThreadMessages reads ref's thread, oldest first.
	ThreadMessages(ctx context.Context, ref ThreadRef) ([]Message, error)
	// UserName is a user's handle and display name.
	UserName(ctx context.Context, userID string) (handle, name string, err error)
	Run(ctx context.Context, onEvent func(context.Context, IncomingEvent)) error
}
