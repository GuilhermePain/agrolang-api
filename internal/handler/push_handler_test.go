package handler_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GuilhermePain/agrolang-api/internal/handler"
	"github.com/GuilhermePain/agrolang-api/internal/model"
)

type fakePushStore struct {
	saved   []model.PushSubscription
	deleted []string
}

func (f *fakePushStore) Save(_ context.Context, _ string, s model.PushSubscription) error {
	f.saved = append(f.saved, s)
	return nil
}

func (f *fakePushStore) Delete(_ context.Context, _, endpoint string) error {
	f.deleted = append(f.deleted, endpoint)
	return nil
}

func pushBody(endpoint string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return fmt.Sprintf(`{"endpoint":%q,"expirationTime":null,"keys":{"p256dh":%q,"auth":%q}}`,
		endpoint, enc(make([]byte, 65)), enc(make([]byte, 16)))
}

func pushRequest(key string, store *fakePushStore, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	handler.NewPushHandler(store, key).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, authed(httptest.NewRequest(method, path, strings.NewReader(body))))
	return rec
}

func TestPushHandler_PublicKey(t *testing.T) {
	rec := pushRequest("PUBLIC", &fakePushStore{}, "GET", "/push/public-key", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"PUBLIC"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = pushRequest("", &fakePushStore{}, "GET", "/push/public-key", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured: status=%d", rec.Code)
	}
}

func TestPushHandler_Subscribe(t *testing.T) {
	for _, endpoint := range []string{
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://web.push.apple.com/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://db5.notify.windows.com/w/?token=abc",
	} {
		store := &fakePushStore{}
		rec := pushRequest("PUBLIC", store, "POST", "/push/subscriptions", pushBody(endpoint))
		if rec.Code != http.StatusNoContent || len(store.saved) != 1 || store.saved[0].Endpoint != endpoint {
			t.Fatalf("%s: status=%d saved=%+v body=%s", endpoint, rec.Code, store.saved, rec.Body.String())
		}
	}
}

func TestPushHandler_Subscribe_RejectsBadInput(t *testing.T) {
	bodies := map[string]string{
		"not json":      "{",
		"plain http":    pushBody("http://fcm.googleapis.com/x"),
		"internal host": pushBody("https://localhost/x"),
		"lookalike":     pushBody("https://fcm.googleapis.com.evil.com/x"),
		"suffix trick":  pushBody("https://evilpush.apple.com/x"),
		"other port":    pushBody("https://fcm.googleapis.com:8443/x"),
		"missing keys":  `{"endpoint":"https://fcm.googleapis.com/x"}`,
	}
	for name, body := range bodies {
		store := &fakePushStore{}
		rec := pushRequest("PUBLIC", store, "POST", "/push/subscriptions", body)
		if rec.Code != http.StatusBadRequest || len(store.saved) != 0 {
			t.Fatalf("%s: status=%d saved=%+v", name, rec.Code, store.saved)
		}
	}
}

func TestPushHandler_Unsubscribe(t *testing.T) {
	store := &fakePushStore{}
	rec := pushRequest("PUBLIC", store, "DELETE", "/push/subscriptions", `{"endpoint":"https://fcm.googleapis.com/x"}`)
	if rec.Code != http.StatusNoContent || len(store.deleted) != 1 {
		t.Fatalf("status=%d deleted=%v", rec.Code, store.deleted)
	}
}
