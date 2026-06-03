// Package logging provides a structured slog logger that emits Elastic Common
// Schema (ECS) JSON, one object per line, suitable for ingestion by the Elastic
// Stack.
package logging

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"
)

// ecsVersion is the ECS version the emitted documents conform to.
const ecsVersion = "9.0.0"

const serviceName = "fms"

// ecsKeys is the set of attribute keys that are already valid ECS field names
// and are therefore emitted at the top level. Any other attribute is nested
// under labels.*.
var ecsKeys = map[string]bool{
	"error.message":             true,
	"error.stack_trace":         true,
	"event.action":              true,
	"event.kind":                true,
	"event.outcome":             true,
	"event.duration":            true,
	"user.id":                   true,
	"http.request.method":       true,
	"http.response.status_code": true,
	"url.path":                  true,
	"service.version":           true,
	"trace.id":                  true,
	"span.id":                   true,
	"transaction.id":            true,
}

// New returns a logger. In development it uses a human-readable text handler; in
// every other environment it emits ECS JSON.
func New(level slog.Level, env string) *slog.Logger {
	if env == "development" {
		return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	}
	return slog.New(&ecsHandler{
		w:       os.Stdout,
		mu:      &sync.Mutex{},
		level:   level,
		service: serviceName,
	})
}

type ecsHandler struct {
	w       io.Writer
	mu      *sync.Mutex
	level   slog.Leveler
	service string
	attrs   []slog.Attr
}

func (h *ecsHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *ecsHandler) Handle(ctx context.Context, r slog.Record) error {
	out := map[string]any{
		"@timestamp":   r.Time.UTC().Format(time.RFC3339Nano),
		"log.level":    strings.ToLower(r.Level.String()),
		"message":      r.Message,
		"ecs.version":  ecsVersion,
		"service.name": h.service,
	}

	for _, a := range h.attrs {
		appendAttr(out, a)
	}
	r.Attrs(func(a slog.Attr) bool {
		appendAttr(out, a)
		return true
	})

	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		out["trace.id"] = sc.TraceID().String()
		out["span.id"] = sc.SpanID().String()
	}

	buf, err := json.Marshal(out)
	if err != nil {
		return err
	}
	buf = append(buf, '\n')

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err = h.w.Write(buf)
	return err
}

func (h *ecsHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	merged := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	merged = append(merged, h.attrs...)
	merged = append(merged, attrs...)
	return &ecsHandler{w: h.w, mu: h.mu, level: h.level, service: h.service, attrs: merged}
}

func (h *ecsHandler) WithGroup(string) slog.Handler {
	// Groups are not used by this application; ECS field names are explicit.
	return h
}

func appendAttr(out map[string]any, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	if a.Key == "error" {
		if err, ok := a.Value.Any().(error); ok {
			out["error.message"] = err.Error()
			return
		}
	}
	if ecsKeys[a.Key] {
		out[a.Key] = a.Value.Any()
		return
	}
	labels, _ := out["labels"].(map[string]any)
	if labels == nil {
		labels = map[string]any{}
		out["labels"] = labels
	}
	labels[a.Key] = a.Value.Any()
}
