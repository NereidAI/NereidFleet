// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMemorySinkCopiesEvents(t *testing.T) {
	sink := NewMemorySink()
	ctx := context.Background()
	event := Event{Action: ActionJobCreated, JobID: "j1", Outcome: "recorded"}
	if err := sink.Write(ctx, event); err != nil {
		t.Fatal(err)
	}
	listed := sink.List()
	if len(listed) != 1 || listed[0].Action != ActionJobCreated {
		t.Fatalf("unexpected events: %+v", listed)
	}
	listed[0].JobID = "mutated"
	again := sink.List()
	if again[0].JobID != "j1" {
		t.Fatal("List must return a defensive copy")
	}
}

func TestFileSinkWritesJSONLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	events := []Event{
		{Time: time.Now().UTC(), Actor: "sa", Action: ActionJobCreated, JobID: "j1", Outcome: "recorded"},
		{Time: time.Now().UTC(), Actor: "sa", Action: ActionJobDispatched, JobID: "j1", CommandID: "c1", Outcome: "accepted"},
	}
	for _, event := range events {
		if err := sink.Write(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	var lines []Event
	for scanner.Scan() {
		var got Event
		if err := json.Unmarshal(scanner.Bytes(), &got); err != nil {
			t.Fatalf("line is not valid JSON: %v", err)
		}
		lines = append(lines, got)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].Action != ActionJobCreated || lines[1].CommandID != "c1" {
		t.Fatalf("unexpected audit lines: %+v", lines)
	}
}

func TestFileSinkAppendsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	first, err := NewFileSink(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Write(context.Background(), Event{Action: ActionJobCanceled, Outcome: "canceled"}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := NewFileSink(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Write(context.Background(), Event{Action: ActionJobCreated, Outcome: "recorded"}); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := splitNonEmpty(data)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2 appended events", len(lines))
	}
}

func TestActorContext(t *testing.T) {
	ctx := context.Background()
	if got := ActorFrom(ctx, "fallback"); got != "fallback" {
		t.Fatalf("fallback = %q", got)
	}
	ctx = WithActor(ctx, "operator-1")
	if got := ActorFrom(ctx, "fallback"); got != "operator-1" {
		t.Fatalf("actor = %q", got)
	}
	if got := ActorFrom(WithActor(context.Background(), ""), "fallback"); got != "fallback" {
		t.Fatalf("empty actor must fall back, got %q", got)
	}
}

func splitNonEmpty(data []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, b := range data {
		if b == '\n' {
			if i > start {
				out = append(out, data[start:i])
			}
			start = i + 1
		}
	}
	return out
}
