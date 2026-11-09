package push_test

import (
	"context"
	"errors"
	"testing"

	"github.com/GuilhermePain/agrolang-api/internal/push"
)

func TestNoop_ReportsUnavailable(t *testing.T) {
	var s push.Sender = push.Noop{}

	err := s.Send(context.Background(), "user-1", "title", "body")

	if !errors.Is(err, push.ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}
