package sync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// DefaultPullLimit caps how many ops a single Pull returns (03-sync-substrate
// §5.2).
const DefaultPullLimit = 500

// Push status values returned per op.
const (
	StatusAccepted  = "accepted"
	StatusRejected  = "rejected"
	StatusDuplicate = "duplicate"
)

// PushResult is the outcome of a single op in a push batch.
type PushResult struct {
	OpID   string `json:"op_id"`
	Status string `json:"status"` // accepted | rejected | duplicate
	Seq    int64  `json:"seq,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// PushResponse is the result of a push batch.
type PushResponse struct {
	Results []PushResult `json:"results"`
	HeadSeq int64        `json:"head_seq"`
}

// PullResponse is the result of a pull request.
type PullResponse struct {
	Ops       []Op  `json:"ops"`
	HeadSeq   int64 `json:"head_seq"`
	NextSince int64 `json:"next_since"`
}

// Push applies a batch of client ops against the tenant DB in a single
// transaction, ordered by client HLC (03-sync-substrate §5.1). Each op is
// isolated by a SQLite SAVEPOINT so a domain rejection rolls back only that op
// while siblings commit. Idempotency is keyed on op_id: a re-sent op returns its
// previously assigned seq without re-applying.
func Push(ctx context.Context, db *sql.DB, reg *Registry, userID int64, deviceUUID string, ops []Op) (PushResponse, error) {
	ordered := make([]Op, len(ops))
	copy(ordered, ops)
	if err := sortByHLC(ordered); err != nil {
		return PushResponse{}, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PushResponse{}, fmt.Errorf("begin push tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	results := make([]PushResult, 0, len(ordered))
	for i := range ordered {
		op := ordered[i]
		op.DeviceUUID = deviceUUID

		res, err := pushOne(ctx, tx, reg, userID, op)
		if err != nil {
			return PushResponse{}, err
		}
		results = append(results, res)
	}

	head, err := headSeqTx(ctx, tx)
	if err != nil {
		return PushResponse{}, err
	}
	if err := tx.Commit(); err != nil {
		return PushResponse{}, fmt.Errorf("commit push tx: %w", err)
	}
	return PushResponse{Results: results, HeadSeq: head}, nil
}

func pushOne(ctx context.Context, tx *sql.Tx, reg *Registry, userID int64, op Op) (PushResult, error) {
	// Idempotency: a previously accepted op_id returns its assigned seq.
	var seq int64
	switch err := tx.QueryRowContext(ctx, `SELECT seq FROM op_log WHERE op_id = ?`, op.OpID).Scan(&seq); {
	case err == nil:
		return PushResult{OpID: op.OpID, Status: StatusDuplicate, Seq: seq}, nil
	case errors.Is(err, sql.ErrNoRows):
		// not seen before; continue
	default:
		return PushResult{}, fmt.Errorf("idempotency check %s: %w", op.OpID, err)
	}

	applier, ok := reg.Get(op.EntityKind)
	if !ok {
		return PushResult{OpID: op.OpID, Status: StatusRejected, Reason: fmt.Sprintf("unknown entity kind %q", op.EntityKind)}, nil
	}

	if _, err := tx.ExecContext(ctx, `SAVEPOINT op`); err != nil {
		return PushResult{}, fmt.Errorf("savepoint: %w", err)
	}

	if err := applier.Apply(ctx, ApplyCtx{Tx: tx, UserID: userID}, op); err != nil {
		var rej *RejectionError
		if errors.As(err, &rej) {
			if _, rbErr := tx.ExecContext(ctx, `ROLLBACK TO op`); rbErr != nil {
				return PushResult{}, fmt.Errorf("rollback to savepoint: %w", rbErr)
			}
			if _, rlErr := tx.ExecContext(ctx, `RELEASE op`); rlErr != nil {
				return PushResult{}, fmt.Errorf("release savepoint: %w", rlErr)
			}
			return PushResult{OpID: op.OpID, Status: StatusRejected, Reason: rej.Reason}, nil
		}
		return PushResult{}, fmt.Errorf("apply op %s: %w", op.OpID, err)
	}

	payload := op.Payload
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	insRes, err := tx.ExecContext(ctx,
		`INSERT INTO op_log (op_id, device_uuid, hlc, entity_kind, entity_uuid, op_type, payload)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		op.OpID, op.DeviceUUID, op.HLC, op.EntityKind, op.EntityUUID, op.OpType, string(payload),
	)
	if err != nil {
		return PushResult{}, fmt.Errorf("insert op_log %s: %w", op.OpID, err)
	}
	newSeq, err := insRes.LastInsertId()
	if err != nil {
		return PushResult{}, fmt.Errorf("op_log seq %s: %w", op.OpID, err)
	}
	if _, err := tx.ExecContext(ctx, `RELEASE op`); err != nil {
		return PushResult{}, fmt.Errorf("release savepoint: %w", err)
	}
	return PushResult{OpID: op.OpID, Status: StatusAccepted, Seq: newSeq}, nil
}

// Pull returns all ops with seq > since in ascending order, capped at limit,
// and advances the device's sync cursor to the highest seq returned
// (03-sync-substrate §5.2).
func Pull(ctx context.Context, db *sql.DB, userID int64, deviceUUID string, since int64, limit int) (PullResponse, error) {
	if limit <= 0 || limit > DefaultPullLimit {
		limit = DefaultPullLimit
	}

	rows, err := db.QueryContext(ctx,
		`SELECT seq, op_id, device_uuid, hlc, entity_kind, entity_uuid, op_type, payload, created_at
		 FROM op_log WHERE seq > ? ORDER BY seq ASC LIMIT ?`,
		since, limit,
	)
	if err != nil {
		return PullResponse{}, fmt.Errorf("query op_log: %w", err)
	}
	defer rows.Close()

	ops := make([]Op, 0, limit)
	nextSince := since
	for rows.Next() {
		var op Op
		var payload string
		if err := rows.Scan(&op.Seq, &op.OpID, &op.DeviceUUID, &op.HLC, &op.EntityKind,
			&op.EntityUUID, &op.OpType, &payload, &op.CreatedAt); err != nil {
			return PullResponse{}, fmt.Errorf("scan op: %w", err)
		}
		op.Payload = []byte(payload)
		ops = append(ops, op)
		nextSince = op.Seq
	}
	if err := rows.Err(); err != nil {
		return PullResponse{}, fmt.Errorf("iterate op_log: %w", err)
	}

	head, err := headSeq(ctx, db)
	if err != nil {
		return PullResponse{}, err
	}

	if deviceUUID != "" && nextSince > since {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO sync_cursors (device_uuid, last_seq) VALUES (?, ?)
			 ON CONFLICT(device_uuid) DO UPDATE SET
			   last_seq = MAX(last_seq, excluded.last_seq),
			   updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')`,
			deviceUUID, nextSince,
		); err != nil {
			return PullResponse{}, fmt.Errorf("advance sync cursor: %w", err)
		}
	}

	return PullResponse{Ops: ops, HeadSeq: head, NextSince: nextSince}, nil
}

// sortByHLC stably orders ops by client HLC. An op with an unparseable HLC is a
// client bug; surface it as an error so the whole batch fails loudly.
func sortByHLC(ops []Op) error {
	type keyed struct {
		op  Op
		hlc HLC
	}
	items := make([]keyed, len(ops))
	for i := range ops {
		h, err := ParseHLC(ops[i].HLC)
		if err != nil {
			return fmt.Errorf("op %s: %w", ops[i].OpID, err)
		}
		items[i] = keyed{op: ops[i], hlc: h}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].hlc.Compare(items[j].hlc) < 0
	})
	for i := range items {
		ops[i] = items[i].op
	}
	return nil
}

func headSeq(ctx context.Context, db *sql.DB) (int64, error) {
	var head int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM op_log`).Scan(&head); err != nil {
		return 0, fmt.Errorf("head seq: %w", err)
	}
	return head, nil
}

func headSeqTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	var head int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM op_log`).Scan(&head); err != nil {
		return 0, fmt.Errorf("head seq: %w", err)
	}
	return head, nil
}
