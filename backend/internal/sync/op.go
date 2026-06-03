// Package sync is the event-sourcing backbone every offline-capable domain
// feature plugs into (Architecture §7, §8, §9; spec 03-sync-substrate). It owns
// the generic append-only op-log, ordering, idempotency, tombstones and the
// applier registry — but no concrete entity knowledge. Domain features register
// an Applier per entity kind so this package stays free of domain imports
// (import-direction rules, Architecture §3).
package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
)

// Op record types (03-sync-substrate §3).
const (
	OpCreate = "create"
	OpUpdate = "update"
	OpDelete = "delete"
)

// Op is a single operation in the log. Seq is 0 until the server accepts and
// orders it; Payload carries the changed fields only (partial for updates,
// possibly empty for deletes).
type Op struct {
	Seq        int64           `json:"seq"`
	OpID       string          `json:"op_id"`
	DeviceUUID string          `json:"device_uuid"`
	HLC        string          `json:"hlc"`
	EntityKind string          `json:"entity_kind"`
	EntityUUID string          `json:"entity_uuid"`
	OpType     string          `json:"op_type"`
	Payload    json.RawMessage `json:"payload"`
	CreatedAt  string          `json:"created_at"`
}

// ApplyCtx carries the per-op transaction and authenticated principal into an
// Applier. The Tx is the single tenant DB transaction wrapping the whole push
// batch; each op runs inside its own SQLite SAVEPOINT for isolation.
type ApplyCtx struct {
	Tx     *sql.Tx
	UserID int64
}

// Applier validates and projects ops for one entity kind. Implementations live
// in domain feature packages and register themselves on the Registry at server
// construction.
type Applier interface {
	Kind() string
	// Apply validates domain invariants for op against the current projection,
	// then mutates the projection table(s). Returning a *RejectionError refuses
	// the op (surfaced to the client as a rejection); any other error aborts the
	// batch.
	Apply(ctx context.Context, ac ApplyCtx, op Op) error
}

// RejectionError is a clean domain rejection: the op is refused, not persisted,
// and its per-op effects rolled back, while sibling ops in the batch commit.
// The Reason is surfaced to the client.
type RejectionError struct{ Reason string }

func (e *RejectionError) Error() string { return e.Reason }

// Reject builds a RejectionError with the given human-readable reason.
func Reject(reason string) error { return &RejectionError{Reason: reason} }

// Registry maps entity kind to its Applier. It is populated at server
// construction by the feature specs and is safe for concurrent use.
type Registry struct {
	mu       sync.RWMutex
	appliers map[string]Applier
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{appliers: make(map[string]Applier)}
}

// Register adds (or replaces) the applier for its entity kind.
func (r *Registry) Register(a Applier) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appliers[a.Kind()] = a
}

// Get returns the applier registered for kind, if any.
func (r *Registry) Get(kind string) (Applier, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.appliers[kind]
	return a, ok
}
