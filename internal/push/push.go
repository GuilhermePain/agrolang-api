// Package push is the seam for Web Push notifications. Phase 1 of the demo
// generator ships only the noop sender; the PWA work swaps in a real one.
package push

import (
	"context"
	"errors"
)

// ErrUnavailable means no push backend is configured. Callers report it as
// "unavailable", not as a failure.
var ErrUnavailable = errors.New("push: no sender configured")

// Sender delivers a push notification to every device the user subscribed.
type Sender interface {
	Send(ctx context.Context, userID, title, body string) error
}

// Noop is the sender used until real push exists.
type Noop struct{}

func (Noop) Send(context.Context, string, string, string) error {
	return ErrUnavailable
}
