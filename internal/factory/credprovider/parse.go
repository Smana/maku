// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/envelope"
)

// Fixed contract constants shared with Substrate configuration and Phases 2-4.
const (
	DefaultProviderName     = "maku-github"
	DefaultActorTrustDomain = "substrate-actor.local"
	FormatBearer            = "bearer"
	FormatGitBasic          = "git-basic"
)

// Request parsing sentinels.
var (
	ErrInvalidURI      = errors.New("invalid credential URI")
	ErrInvalidSPIFFEID = errors.New("invalid actor SPIFFE ID")
	ErrRunMismatch     = errors.New("actor SPIFFE ID does not match credential URI run ID")
)

type parsedRequest struct {
	RunID    string
	Format   string
	Atespace string
}

func parseRequest(uri, spiffeID, providerName, trustDomain, namePrefix string) (parsedRequest, error) {
	if providerName == "" {
		providerName = DefaultProviderName
	}
	if trustDomain == "" {
		trustDomain = DefaultActorTrustDomain
	}
	rest, ok := strings.CutPrefix(uri, "ate-secret://"+providerName+"/")
	if !ok {
		return parsedRequest{}, ErrInvalidURI
	}
	uriRunID, format, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(format, "/") || !envelope.ValidID(uriRunID) {
		return parsedRequest{}, ErrInvalidURI
	}
	if format != FormatBearer && format != FormatGitBasic {
		return parsedRequest{}, ErrInvalidURI
	}
	actorRest, ok := strings.CutPrefix(spiffeID, "spiffe://"+trustDomain+"/ateom-for-actor/")
	if !ok {
		return parsedRequest{}, ErrInvalidSPIFFEID
	}
	atespace, actorName, ok := strings.Cut(actorRest, "/")
	if !ok || atespace == "" || strings.Contains(actorName, "/") {
		return parsedRequest{}, ErrInvalidSPIFFEID
	}
	spiffeRunID, ok := strings.CutPrefix(actorName, namePrefix)
	if !ok || !envelope.ValidID(spiffeRunID) {
		return parsedRequest{}, ErrInvalidSPIFFEID
	}
	if spiffeRunID != uriRunID {
		return parsedRequest{}, fmt.Errorf("%w", ErrRunMismatch)
	}
	return parsedRequest{RunID: uriRunID, Format: format, Atespace: atespace}, nil
}

// formatFromURI extracts the format label when URI parsing succeeded far enough to name one.
func formatFromURI(uri, providerName string) string {
	if providerName == "" {
		providerName = DefaultProviderName
	}
	rest, ok := strings.CutPrefix(uri, "ate-secret://"+providerName+"/")
	if !ok {
		return ""
	}
	_, format, ok := strings.Cut(rest, "/")
	if !ok || (format != FormatBearer && format != FormatGitBasic) {
		return ""
	}
	return format
}
