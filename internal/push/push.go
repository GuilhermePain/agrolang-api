// Package push delivers Web Push notifications to subscribed devices.
package push

import (
	"context"
	"errors"
)

// ErrUnavailable means no push backend is configured. Callers report it as
// "unavailable", not as a failure.
var ErrUnavailable = errors.New("push: no sender configured")

// ErrNoDevices means the user has no device subscribed.
var ErrNoDevices = errors.New("push: no subscribed device")

// Sender delivers a push notification to every device the user subscribed.
type Sender interface {
	Send(ctx context.Context, userID, title, body string) error
}

// Noop is the sender used when no VAPID keys are configured.
type Noop struct{}

func (Noop) Send(context.Context, string, string, string) error {
	return ErrUnavailable
}
