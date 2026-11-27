package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GuilhermePain/agrolang-api/internal/model"
)

// PushRepository stores the devices that opted in to Web Push.
type PushRepository struct {
	pool *pgxpool.Pool
}

func NewPushRepository(pool *pgxpool.Pool) *PushRepository {
	return &PushRepository{pool: pool}
}

// Save upserts by endpoint. A device that logs in with another account moves
// to that account, so it never receives the previous user's alerts.
func (r *PushRepository) Save(ctx context.Context, userID string, s model.PushSubscription) error {
	const query = `
		INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (endpoint) DO UPDATE
		SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth`

	if _, err := r.pool.Exec(ctx, query, s.Endpoint, userID, s.P256dh, s.Auth); err != nil {
		return fmt.Errorf("repository: save push subscription: %w", err)
	}
	return nil
}

func (r *PushRepository) ListForUser(ctx context.Context, userID string) ([]model.PushSubscription, error) {
	const query = `SELECT endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = $1`

	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("repository: list push subscriptions: %w", err)
	}
	defer rows.Close()

	var subs []model.PushSubscription
	for rows.Next() {
		var s model.PushSubscription
		if err := rows.Scan(&s.Endpoint, &s.P256dh, &s.Auth); err != nil {
			return nil, fmt.Errorf("repository: scan push subscription: %w", err)
		}
		subs = append(subs, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repository: list push subscriptions: %w", err)
	}
	return subs, nil
}

// Delete removes the user's subscription for the endpoint. Deleting one that
// does not exist is not an error.
func (r *PushRepository) Delete(ctx context.Context, userID, endpoint string) error {
	const query = `DELETE FROM push_subscriptions WHERE user_id = $1 AND endpoint = $2`

	if _, err := r.pool.Exec(ctx, query, userID, endpoint); err != nil {
		return fmt.Errorf("repository: delete push subscription: %w", err)
	}
	return nil
}
