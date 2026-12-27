// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package nereidlink

import (
	"errors"

	"github.com/nereidai/nereidfleet/internal/config"
)

// ErrLinkAdapterUnavailable is returned by the default build until the
// NereidLink northbound SDK adapter implementation is enabled.
var ErrLinkAdapterUnavailable = errors.New(
	"nereidlink adapter unavailable: build with `-tags linkadapter`",
)

// Adapter is the compile-safe placeholder for the real NereidLink
// ConnectivityPort implementation. The tagged implementation will replace
// this type while keeping the constructor signature stable.
type Adapter struct{}

// New constructs the NereidLink adapter. The default build intentionally
// returns ErrLinkAdapterUnavailable without importing the upstream SDK.
func New(_ config.LinkConfig) (*Adapter, error) {
	return nil, ErrLinkAdapterUnavailable
}
