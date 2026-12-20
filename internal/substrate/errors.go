// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	// ErrNotFound reports a missing Substrate resource (gRPC NotFound).
	ErrNotFound = errors.New("substrate: not found")
	// ErrAlreadyExists reports a duplicate Substrate resource (gRPC AlreadyExists).
	ErrAlreadyExists = errors.New("substrate: already exists")
	// ErrResourceExhausted reports worker pool capacity exhaustion (gRPC ResourceExhausted).
	ErrResourceExhausted = errors.New("substrate: resource exhausted")
	// ErrPermissionDenied reports an OpenFGA or mTLS authorization refusal (gRPC PermissionDenied).
	ErrPermissionDenied = errors.New("substrate: permission denied")
	// ErrAlreadyStarted reports a 409 Conflict from POST /maku/start for a different runID.
	ErrAlreadyStarted = errors.New("substrate: already started")
)

// mapGRPCError wraps err with the matching typed sentinel when gRPC returned a
// recognized status code, preserving both the sentinel and the underlying status error.
func mapGRPCError(op string, err error) error {
	if err == nil {
		return nil
	}
	var sentinel error
	switch status.Code(err) {
	case codes.NotFound:
		sentinel = ErrNotFound
	case codes.AlreadyExists:
		sentinel = ErrAlreadyExists
	case codes.ResourceExhausted:
		sentinel = ErrResourceExhausted
	case codes.PermissionDenied:
		sentinel = ErrPermissionDenied
	}
	if sentinel != nil {
		return fmt.Errorf("substrate %s: %w: %w", op, sentinel, err)
	}
	return fmt.Errorf("substrate %s: %w", op, err)
}
