// SPDX-License-Identifier: Apache-2.0

// Package credprovider implements the Agent Substrate CredentialProvider gRPC
// service inside maku-factory. It authenticates atenet-egress by mTLS SPIFFE
// client certificate, binds actor_spiffe_id to the requested credential URI,
// checks AgentRun liveness, Atespace/dataClass match, task or ledger binding,
// and AnnForgeAPI, then mints and caches per-run GitHub tokens via minter.
package credprovider
