// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
)

// The two repositories and three callers the API's tests share.
const (
	coordPrimary = "Smana/public-contracts"
	coordOther   = "Smana/public-consumer"
)

// coordAccess is the D4 check by principal and by login.
type coordAccess struct{ principals, logins map[string]bool }

func (a coordAccess) CanWrite(_ context.Context, p authn.Principal, repository string) (bool, error) {
	return a.principals[p.ID+"|"+repository], nil
}

func (a coordAccess) CanWriteLogin(_ context.Context, repository, login string) (bool, error) {
	return a.logins[strings.ToLower(login)+"|"+repository], nil
}

// coordLogins links a ZITADEL sub to a GitHub login.
type coordLogins map[string]string

func (l coordLogins) Login(_ context.Context, sub, _ string) (string, error) { return l[sub], nil }

var (
	coordHuman  = authn.Principal{Kind: envelope.ActorHuman, ID: "human:291", Sub: "291"}
	coordReader = authn.Principal{Kind: envelope.ActorHuman, ID: "human:8", Sub: "8"}
	coordSlack  = authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true}
)
