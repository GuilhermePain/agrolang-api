package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GuilhermePain/agrolang-api/internal/model"
)

// invalidTextRepresentation is Postgres' SQLSTATE for a malformed UUID.
const invalidTextRepresentation = "22P02"

// DemoRepository backs the pitch/demo alert generator. Every method is scoped
// to the user and only ever touches rows of alerts flagged is_demo.
type DemoRepository struct {
	pool *pgxpool.Pool
}

func NewDemoRepository(pool *pgxpool.Pool) *DemoRepository {
	return &DemoRepository{pool: pool}
}

// DemoTarget is what the generator needs about a property it may fire at.
type DemoTarget struct {
	PropertyID string
	ProducerID string
	Phone      string
}

// TargetForUser returns the property's producer data, but only if the
// property belongs to the user. Missing, foreign and malformed IDs all yield
// ErrNotFound.
func (r *DemoRepository) TargetForUser(ctx context.Context, propertyID, userID string) (DemoTarget, error) {
	const query = `
		SELECT p.id, pr.id, pr.whatsapp_phone
		FROM properties p
		JOIN producers pr ON pr.id = p.producer_id
		WHERE p.id = $1 AND pr.user_id = $2`

	var t DemoTarget
	err := r.pool.QueryRow(ctx, query, propertyID, userID).Scan(&t.PropertyID, &t.ProducerID, &t.Phone)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return DemoTarget{}, ErrNotFound
	}
	if err != nil {
		return DemoTarget{}, fmt.Errorf("repository: demo target: %w", err)
	}
	return t, nil
}

// CreateAlert inserts an alert flagged is_demo.
func (r *DemoRepository) CreateAlert(ctx context.Context, a model.Alert) (model.Alert, error) {
	const query = `
		INSERT INTO alerts (property_id, level, alert_type, period_start, period_end, is_demo)
		VALUES ($1, $2, $3, $4, $5, true)
		RETURNING id, property_id, level, alert_type, period_start, period_end, triggered_at, resolved_at`

	var created model.Alert
	err := r.pool.QueryRow(ctx, query, a.PropertyID, a.Level, a.AlertType, a.PeriodStart, a.PeriodEnd).Scan(
		&created.ID, &created.PropertyID, &created.Level, &created.AlertType,
		&created.PeriodStart, &created.PeriodEnd, &created.TriggeredAt, &created.ResolvedAt,
	)
	if err != nil {
		return model.Alert{}, fmt.Errorf("repository: create demo alert: %w", err)
	}
	return created, nil
}

// AdvanceLogForUser moves a demo notification one step: sent -> delivered ->
// read. A log that is missing, foreign, tied to a real alert or already read
// yields ErrNotFound.
func (r *DemoRepository) AdvanceLogForUser(ctx context.Context, logID, userID string) (model.NotificationLog, error) {
	const query = `
		UPDATE notification_logs n
		SET status       = CASE n.status WHEN 'sent' THEN 'delivered' ELSE 'read' END,
		    delivered_at = CASE n.status WHEN 'sent' THEN now() ELSE COALESCE(n.delivered_at, now()) END,
		    read_at      = CASE n.status WHEN 'sent' THEN n.read_at ELSE now() END
		FROM alerts a, producers pr
		WHERE n.id = $1
		  AND n.status IN ('sent', 'delivered')
		  AND a.id = n.alert_id AND a.is_demo
		  AND pr.id = n.producer_id AND pr.user_id = $2
		RETURNING n.id, n.alert_id, n.producer_id, n.property_id, n.phone, n.message, n.status,
		          n.sent_at, n.delivered_at, n.read_at, n.error_message`

	var n model.NotificationLog
	err := r.pool.QueryRow(ctx, query, logID, userID).Scan(
		&n.ID, &n.AlertID, &n.ProducerID, &n.PropertyID,
		&n.Phone, &n.Message, &n.Status, &n.SentAt,
		&n.DeliveredAt, &n.ReadAt, &n.ErrorMessage,
	)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return model.NotificationLog{}, ErrNotFound
	}
	if err != nil {
		return model.NotificationLog{}, fmt.Errorf("repository: advance demo log: %w", err)
	}
	return n, nil
}

// ResolveForUser resolves the user's open demo alerts and returns how many.
func (r *DemoRepository) ResolveForUser(ctx context.Context, userID string) (int, error) {
	const query = `
		UPDATE alerts a
		SET resolved_at = now()
		FROM properties p, producers pr
		WHERE a.is_demo AND a.resolved_at IS NULL
		  AND p.id = a.property_id
		  AND pr.id = p.producer_id AND pr.user_id = $1`

	res, err := r.pool.Exec(ctx, query, userID)
	if err != nil {
		return 0, fmt.Errorf("repository: resolve demo alerts: %w", err)
	}
	return int(res.RowsAffected()), nil
}

// ClearForUser deletes the user's demo alerts and the notification logs tied
// to them, and returns how many alerts were removed. Logs go first because
// their alert_id FK is ON DELETE SET NULL and would otherwise leave orphans.
func (r *DemoRepository) ClearForUser(ctx context.Context, userID string) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("repository: clear demo begin: %w", err)
	}
	defer tx.Rollback(ctx)

	const deleteLogs = `
		DELETE FROM notification_logs n
		USING alerts a, producers pr
		WHERE a.id = n.alert_id AND a.is_demo
		  AND pr.id = n.producer_id AND pr.user_id = $1`
	if _, err := tx.Exec(ctx, deleteLogs, userID); err != nil {
		return 0, fmt.Errorf("repository: clear demo logs: %w", err)
	}

	const deleteAlerts = `
		DELETE FROM alerts a
		USING properties p, producers pr
		WHERE a.is_demo
		  AND p.id = a.property_id
		  AND pr.id = p.producer_id AND pr.user_id = $1`
	res, err := tx.Exec(ctx, deleteAlerts, userID)
	if err != nil {
		return 0, fmt.Errorf("repository: clear demo alerts: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("repository: clear demo commit: %w", err)
	}
	return int(res.RowsAffected()), nil
}

func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == invalidTextRepresentation
}
