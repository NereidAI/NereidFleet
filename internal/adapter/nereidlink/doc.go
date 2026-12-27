// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package nereidlink implements port.ConnectivityPort against the
// NereidLink northbound Go SDK. The default build is compile-safe: New
// returns ErrLinkAdapterUnavailable and does not import the SDK. A build
// with the linkadapter tag can wire the SDK implementation while keeping
// SDK types behind this package boundary.
package nereidlink
