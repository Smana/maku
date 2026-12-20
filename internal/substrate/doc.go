// SPDX-License-Identifier: Apache-2.0

// Package substrate is Maku's pure Agent Substrate client seam: an mTLS gRPC wrapper
// around ateapiv1.ControlClient with live client-certificate reload, typed sentinel
// errors, and an atenet-router HTTP CONNECT client for the Actor loopback harness
// control server (/maku/{start,status,begin-agent,stop}).
//
// It carries zero Kubernetes or controller-runtime imports. Only maku-run-controller
// (internal/runctl and internal/app/runcontroller.go) imports this package.
package substrate
