package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const AuditGenesisHash = "GENESIS"

// AuditEvent is an immutable, SHA-256 hash-chained compliance ledger entry.
type AuditEvent struct {
	Seq          int64          `json:"seq"`
	ID           string         `json:"id"`
	PipelineName string         `json:"pipeline_name"`
	DocumentID   string         `json:"document_id,omitempty"`
	Action       string         `json:"action"`
	Actor        string         `json:"actor"`
	ActorType    string         `json:"actor_type"` // system | human | api_token | mcp_agent
	Details      map[string]any `json:"details,omitempty"`
	PrevHash     string         `json:"prev_hash"`
	EntryHash    string         `json:"entry_hash"`
	CreatedAt    string         `json:"created_at"`
}

// AuditChainReport summarizes the cryptographic integrity check of audit_events.
type AuditChainReport struct {
	Valid            bool   `json:"valid"`
	TotalEvents      int    `json:"total_events"`
	HeadHash         string `json:"head_hash"`
	FirstTamperedSeq int64  `json:"first_tampered_seq,omitempty"`
	FirstTamperedID  string `json:"first_tampered_id,omitempty"`
	FailureReason    string `json:"failure_reason,omitempty"`
}

func computeAuditEntryHash(prevHash, id, pipelineName, docID, action, actor, actorType, detailsJSON, createdAt string) string {
	h := sha256.New()
	for i, part := range []string{prevHash, id, pipelineName, docID, action, actor, actorType, detailsJSON, createdAt} {
		if i > 0 {
			_, _ = h.Write([]byte{'|'})
		}
		_, _ = h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func newAuditID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "aud_" + hex.EncodeToString(b[:])
}

// AppendAuditEvent appends a serialized, SHA-256 hash-chained entry to audit_events.
func (s *Store) AppendAuditEvent(ctx context.Context, ev AuditEvent) (AuditEvent, error) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()

	if strings.TrimSpace(ev.ID) == "" {
		ev.ID = newAuditID()
	}
	if strings.TrimSpace(ev.Actor) == "" {
		ev.Actor = "system"
	}
	if strings.TrimSpace(ev.ActorType) == "" {
		ev.ActorType = "system"
	}
	if strings.TrimSpace(ev.CreatedAt) == "" {
		ev.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	detailsJSON := "{}"
	if len(ev.Details) > 0 {
		if raw, err := json.Marshal(ev.Details); err == nil {
			detailsJSON = string(raw)
		}
	}

	// Acquire a write lock up front via BEGIN IMMEDIATE on a dedicated SQLite connection
	// so concurrent OS processes (e.g. `tapis up` + `tapis mcp`) sharing the same DB
	// can never read the same prev_hash or hit a read->write lock-upgrade deadlock.
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		conn, err := s.db.Conn(ctx)
		if err != nil {
			return AuditEvent{}, err
		}
		if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
			_ = conn.Close()
			if strings.Contains(strings.ToLower(err.Error()), "locked") || strings.Contains(strings.ToLower(err.Error()), "busy") {
				lastErr = err
				select {
				case <-ctx.Done():
					return AuditEvent{}, ctx.Err()
				case <-time.After(time.Duration(25*(attempt+1)) * time.Millisecond):
					continue
				}
			}
			return AuditEvent{}, err
		}

		rollbackAndClose := func() {
			rbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(rbCtx, `ROLLBACK`)
			_ = conn.Close()
		}

		prevHash := AuditGenesisHash
		var lastHash string
		err = conn.QueryRowContext(ctx, `SELECT entry_hash FROM audit_events ORDER BY seq DESC LIMIT 1`).Scan(&lastHash)
		if err == nil && strings.TrimSpace(lastHash) != "" {
			prevHash = lastHash
		} else if err != nil && err != sql.ErrNoRows {
			rollbackAndClose()
			return AuditEvent{}, err
		}

		ev.PrevHash = prevHash
		ev.EntryHash = computeAuditEntryHash(
			ev.PrevHash, ev.ID, ev.PipelineName, ev.DocumentID, ev.Action,
			ev.Actor, ev.ActorType, detailsJSON, ev.CreatedAt,
		)

		res, err := conn.ExecContext(ctx, `
			INSERT INTO audit_events
				(id, pipeline_name, document_id, action, actor, actor_type, details_json, prev_hash, entry_hash, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, ev.ID, ev.PipelineName, ev.DocumentID, ev.Action, ev.Actor, ev.ActorType, detailsJSON, ev.PrevHash, ev.EntryHash, ev.CreatedAt)
		if err != nil {
			rollbackAndClose()
			return AuditEvent{}, err
		}
		if seq, seqErr := res.LastInsertId(); seqErr == nil {
			ev.Seq = seq
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			rollbackAndClose()
			return AuditEvent{}, err
		}
		_ = conn.Close()
		return ev, nil
	}
	return AuditEvent{}, fmt.Errorf("append audit event after retries: %w", lastErr)
}

// ListAuditEvents returns recent hash-chained audit events optionally filtered by pipeline and/or document.
func (s *Store) ListAuditEvents(ctx context.Context, pipelineName, docID string, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var conds []string
	var args []any
	if strings.TrimSpace(pipelineName) != "" {
		conds = append(conds, "pipeline_name = ?")
		args = append(args, strings.TrimSpace(pipelineName))
	}
	if strings.TrimSpace(docID) != "" {
		conds = append(conds, "document_id = ?")
		args = append(args, strings.TrimSpace(docID))
	}
	q := `SELECT seq, id, pipeline_name, document_id, action, actor, actor_type, details_json, prev_hash, entry_hash, created_at FROM audit_events`
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY seq DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.roDB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AuditEvent
	for rows.Next() {
		var ev AuditEvent
		var detailsJSON string
		if err := rows.Scan(&ev.Seq, &ev.ID, &ev.PipelineName, &ev.DocumentID, &ev.Action, &ev.Actor, &ev.ActorType, &detailsJSON, &ev.PrevHash, &ev.EntryHash, &ev.CreatedAt); err != nil {
			return nil, err
		}
		if detailsJSON != "" && detailsJSON != "{}" {
			_ = json.Unmarshal([]byte(detailsJSON), &ev.Details)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// VerifyAuditChain walks the entire audit_events ledger in ascending seq order and verifies
// every prev_hash link and SHA-256 entry_hash digest to detect tampering or row deletion.
func (s *Store) VerifyAuditChain(ctx context.Context) (AuditChainReport, error) {
	rows, err := s.roDB.QueryContext(ctx, `
		SELECT seq, id, pipeline_name, document_id, action, actor, actor_type, details_json, prev_hash, entry_hash, created_at
		FROM audit_events
		ORDER BY seq ASC
	`)
	if err != nil {
		return AuditChainReport{}, err
	}
	defer rows.Close()

	expectedPrev := AuditGenesisHash
	count := 0
	for rows.Next() {
		var seq int64
		var id, pipe, docID, action, actor, actorType, detailsJSON, prevHash, entryHash, createdAt string
		if err := rows.Scan(&seq, &id, &pipe, &docID, &action, &actor, &actorType, &detailsJSON, &prevHash, &entryHash, &createdAt); err != nil {
			return AuditChainReport{}, err
		}
		count++
		if prevHash != expectedPrev {
			return AuditChainReport{
				Valid:            false,
				TotalEvents:      count,
				HeadHash:         expectedPrev,
				FirstTamperedSeq: seq,
				FirstTamperedID:  id,
				FailureReason:    fmt.Sprintf("broken hash chain at seq %d (%s): prev_hash mismatch (possible deleted or reordered row)", seq, id),
			}, nil
		}
		wantHash := computeAuditEntryHash(prevHash, id, pipe, docID, action, actor, actorType, detailsJSON, createdAt)
		if entryHash != wantHash {
			return AuditChainReport{
				Valid:            false,
				TotalEvents:      count,
				HeadHash:         expectedPrev,
				FirstTamperedSeq: seq,
				FirstTamperedID:  id,
				FailureReason:    fmt.Sprintf("tampered audit payload at seq %d (%s): entry_hash mismatch", seq, id),
			}, nil
		}
		expectedPrev = entryHash
	}
	if err := rows.Err(); err != nil {
		return AuditChainReport{}, err
	}
	return AuditChainReport{
		Valid:       true,
		TotalEvents: count,
		HeadHash:    expectedPrev,
	}, nil
}
