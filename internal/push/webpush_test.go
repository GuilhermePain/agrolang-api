package push_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/push"
)

type fakeStore struct {
	subs    []model.PushSubscription
	deleted []string
}

func (f *fakeStore) ListForUser(context.Context, string) ([]model.PushSubscription, error) {
	return f.subs, nil
}

func (f *fakeStore) Delete(_ context.Context, _, endpoint string) error {
	f.deleted = append(f.deleted, endpoint)
	return nil
}

// newSub builds a subscription with real keys so payload encryption runs.
func newSub(t *testing.T, endpoint string) model.PushSubscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("secret: %v", err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	return model.PushSubscription{Endpoint: endpoint, P256dh: enc(key.PublicKey().Bytes()), Auth: enc(secret)}
}

func TestWebPush_Send(t *testing.T) {
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("vapid: %v", err)
	}

	var bodies int
	var authorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			bodies++
		}
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusCreated)
		case "/gone":
			w.WriteHeader(http.StatusGone)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	send := func(store *fakeStore) error {
		return push.NewWebPush(store, public, private, "https://example.com").
			Send(context.Background(), "user-1", "title", "body")
	}

	t.Run("no devices", func(t *testing.T) {
		if err := send(&fakeStore{}); !errors.Is(err, push.ErrNoDevices) {
			t.Fatalf("want ErrNoDevices, got %v", err)
		}
	})
	t.Run("one delivered is success and gone ones are removed", func(t *testing.T) {
		bodies = 0
		store := &fakeStore{subs: []model.PushSubscription{newSub(t, server.URL+"/gone"), newSub(t, server.URL+"/ok")}}
		if err := send(store); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if bodies != 2 || authorization == "" {
			t.Fatalf("want 2 signed encrypted posts, got %d, auth=%q", bodies, authorization)
		}
		if len(store.deleted) != 1 || store.deleted[0] != server.URL+"/gone" {
			t.Fatalf("deleted = %v", store.deleted)
		}
	})
	t.Run("all gone means no devices", func(t *testing.T) {
		store := &fakeStore{subs: []model.PushSubscription{newSub(t, server.URL+"/gone")}}
		if err := send(store); !errors.Is(err, push.ErrNoDevices) {
			t.Fatalf("want ErrNoDevices, got %v", err)
		}
	})
	t.Run("server error is a failure", func(t *testing.T) {
		store := &fakeStore{subs: []model.PushSubscription{newSub(t, server.URL+"/boom")}}
		err := send(store)
		if err == nil || errors.Is(err, push.ErrNoDevices) {
			t.Fatalf("want delivery error, got %v", err)
		}
		if len(store.deleted) != 0 {
			t.Fatalf("must keep the subscription: %v", store.deleted)
		}
	})
}
