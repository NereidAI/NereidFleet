// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package nereidlink

import (
	"errors"
	"testing"

	"github.com/nereidai/nereidfleet/internal/config"
)

func TestDefaultBuildReturnsLinkAdapterUnavailable(t *testing.T) {
	adapter, err := New(config.LinkConfig{
		BaseURL:      "https://link.example",
		ClientID:     "fleet-sa",
		ClientSecret: "test-secret",
		TokenURL:     "https://link.example/oauth/token",
	})
	if adapter != nil {
		t.Fatalf("adapter=%v want nil", adapter)
	}
	if !errors.Is(err, ErrLinkAdapterUnavailable) {
		t.Fatalf("err=%v want ErrLinkAdapterUnavailable", err)
	}
}
