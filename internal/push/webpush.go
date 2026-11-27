package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/GuilhermePain/agrolang-api/internal/model"
)

const (
	// ttlSeconds is how long the push service keeps an undelivered message.
	ttlSeconds  = 3600
	sendTimeout = 10 * time.Second
)

// SubscriptionStore is the persistence WebPush needs.
type SubscriptionStore interface {
	ListForUser(ctx context.Context, userID string) ([]model.PushSubscription, error)
	Delete(ctx context.Context, userID, endpoint string) error
}

// WebPush sends VAPID-signed notifications to every device of a user.
type WebPush struct {
	store      SubscriptionStore
	publicKey  string
	privateKey string
	subject    string
	client     *http.Client
}

func NewWebPush(store SubscriptionStore, publicKey, privateKey, subject string) *WebPush {
	return &WebPush{
		store:      store,
		publicKey:  publicKey,
		privateKey: privateKey,
		subject:    subject,
		client: &http.Client{
			Timeout: sendTimeout,
			// Endpoints are client-supplied: never follow them elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Send succeeds when at least one device accepts the message. Subscriptions
// the push service reports as gone are removed.
func (w *WebPush) Send(ctx context.Context, userID, title, body string) error {
	subs, err := w.store.ListForUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("push: list subscriptions: %w", err)
	}

	payload, err := json.Marshal(map[string]string{"title": title, "body": body, "url": "/notifications"})
	if err != nil {
		return fmt.Errorf("push: encode payload: %w", err)
	}

	delivered, gone := 0, 0
	var errs []error
	for _, s := range subs {
		status, err := w.deliver(ctx, s, payload)
		switch {
		case err != nil:
			errs = append(errs, err)
		case status == http.StatusNotFound || status == http.StatusGone:
			gone++
			if err := w.store.Delete(ctx, userID, s.Endpoint); err != nil {
				log.Printf("push: delete expired subscription: %v", err)
			}
		case status >= 200 && status < 300:
			delivered++
		default:
			errs = append(errs, fmt.Errorf("push: service answered %d", status))
		}
	}

	switch {
	case delivered > 0:
		if len(errs) > 0 {
			log.Printf("push: some devices failed: %v", errors.Join(errs...))
		}
		return nil
	case len(subs) == gone:
		return ErrNoDevices
	default:
		return errors.Join(errs...)
	}
}

func (w *WebPush) deliver(ctx context.Context, s model.PushSubscription, payload []byte) (int, error) {
	res, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: s.Endpoint,
		Keys:     webpush.Keys{P256dh: s.P256dh, Auth: s.Auth},
	}, &webpush.Options{
		HTTPClient:      w.client,
		Subscriber:      w.subject,
		TTL:             ttlSeconds,
		Urgency:         webpush.UrgencyHigh,
		VAPIDPublicKey:  w.publicKey,
		VAPIDPrivateKey: w.privateKey,
	})
	if err != nil {
		return 0, fmt.Errorf("push: send: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		reason, _ := io.ReadAll(io.LimitReader(res.Body, 256))
		log.Printf("push: service answered %d: %s", res.StatusCode, reason)
	}
	return res.StatusCode, nil
}
