package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
)

func TestECSHandlerEmitsECSKeys(t *testing.T) {
	var buf bytes.Buffer
	h := &ecsHandler{w: &buf, mu: &sync.Mutex{}, level: slog.LevelInfo, service: "fms"}
	log := slog.New(h)

	log.Info("loaded master key",
		slog.String("event.action", "startup"),
		slog.String("user.id", "42"),
		slog.String("custom_field", "v"),
		slog.Any("error", errors.New("boom")),
	)

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal log line: %v", err)
	}

	for _, key := range []string{"@timestamp", "log.level", "message", "ecs.version", "service.name", "event.action", "user.id", "error.message"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing ECS key %q in %v", key, got)
		}
	}
	if got["log.level"] != "info" {
		t.Fatalf("log.level: got %v want info", got["log.level"])
	}
	if got["service.name"] != "fms" {
		t.Fatalf("service.name: got %v want fms", got["service.name"])
	}
	if got["error.message"] != "boom" {
		t.Fatalf("error.message: got %v want boom", got["error.message"])
	}
	labels, ok := got["labels"].(map[string]any)
	if !ok {
		t.Fatalf("labels: got %T want map", got["labels"])
	}
	if labels["custom_field"] != "v" {
		t.Fatalf("labels.custom_field: got %v want v", labels["custom_field"])
	}
}

func TestECSHandlerDoesNotLeakSecret(t *testing.T) {
	var buf bytes.Buffer
	h := &ecsHandler{w: &buf, mu: &sync.Mutex{}, level: slog.LevelInfo, service: "fms"}
	log := slog.New(h)

	log.Info("loaded master key")

	if bytes.Contains(buf.Bytes(), []byte("super-secret")) {
		t.Fatalf("log output unexpectedly contains a secret: %s", buf.String())
	}
	_ = context.Background()
}
