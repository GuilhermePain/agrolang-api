package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GuilhermePain/agrolang-api/internal/handler"
	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/push"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
)

// fakeDemoStore knows only the test user's properties; any other property ID
// behaves like a missing or foreign one.
type fakeDemoStore struct {
	targets      map[string]repository.DemoTarget
	created      []model.Alert
	targetFor    string
	advancedFor  string
	resolvedFor  string
	clearedFor   string
	advanceLogID string
	createErr    error
}

func (f *fakeDemoStore) TargetForUser(_ context.Context, propertyID, userID string) (repository.DemoTarget, error) {
	f.targetFor = userID
	t, ok := f.targets[propertyID]
	if !ok {
		return repository.DemoTarget{}, repository.ErrNotFound
	}
	return t, nil
}

func (f *fakeDemoStore) CreateAlert(_ context.Context, a model.Alert) (model.Alert, error) {
	if f.createErr != nil {
		return model.Alert{}, f.createErr
	}
	a.ID = "alert-1"
	a.TriggeredAt = time.Now()
	f.created = append(f.created, a)
	return a, nil
}

func (f *fakeDemoStore) AdvanceLogForUser(_ context.Context, logID, userID string) (model.NotificationLog, error) {
	f.advancedFor = userID
	f.advanceLogID = logID
	if logID != "log-1" {
		return model.NotificationLog{}, repository.ErrNotFound
	}
	return model.NotificationLog{ID: logID, Status: model.NotificationStatusDelivered}, nil
}

func (f *fakeDemoStore) ResolveForUser(_ context.Context, userID string) (int, error) {
	f.resolvedFor = userID
	return 2, nil
}

func (f *fakeDemoStore) ClearForUser(_ context.Context, userID string) (int, error) {
	f.clearedFor = userID
	return 3, nil
}

type fakeLogCreator struct {
	created []model.NotificationLog
}

func (f *fakeLogCreator) Create(_ context.Context, n model.NotificationLog) (model.NotificationLog, error) {
	n.ID = "log-1"
	n.SentAt = time.Now()
	f.created = append(f.created, n)
	return n, nil
}

type fakePush struct {
	err     error
	calls   int
	gotUser string
}

func (f *fakePush) Send(_ context.Context, userID, _, _ string) error {
	f.calls++
	f.gotUser = userID
	return f.err
}

type demoResp struct {
	Alert        model.Alert            `json:"alert"`
	Notification *model.NotificationLog `json:"notification"`
	Message      string                 `json:"message"`
	WhatsApp     string                 `json:"whatsapp"`
	Push         string                 `json:"push"`
}

func newDemoFixture(phone string) (*http.ServeMux, *fakeDemoStore, *fakeLogCreator, *fakePush) {
	store := &fakeDemoStore{targets: map[string]repository.DemoTarget{
		"prop-1": {PropertyID: "prop-1", ProducerID: "prod-1", Phone: phone},
	}}
	logs := &fakeLogCreator{}
	sender := &fakePush{}
	mux := http.NewServeMux()
	handler.NewDemoHandler(store, logs, sender).Register(mux)
	return mux, store, logs, sender
}

func demoRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	req := authed(httptest.NewRequest(method, path, strings.NewReader(body)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

const frostBody = `{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["in_app","whatsapp"]}`

func TestDemoHandler_Create_WithWhatsApp(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts", frostBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got demoResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(store.created) != 1 || store.created[0].AlertType != "frost" || store.created[0].Level != "critical" || store.created[0].PropertyID != "prop-1" {
		t.Fatalf("unexpected alert stored: %+v", store.created)
	}
	if got.WhatsApp != "sent" || got.Push != "off" {
		t.Errorf("want whatsapp=sent push=off, got %q/%q", got.WhatsApp, got.Push)
	}
	if !strings.Contains(got.Message, "Risco de geada") {
		t.Errorf("message should be the real BuildMessage text, got %q", got.Message)
	}
	if len(logs.created) != 1 {
		t.Fatalf("want 1 log, got %d", len(logs.created))
	}
	log := logs.created[0]
	if log.AlertID == nil || *log.AlertID != "alert-1" || log.ProducerID != "prod-1" || log.Phone != "5581988887777" || log.Status != model.NotificationStatusSent || log.Message != got.Message {
		t.Errorf("unexpected log: %+v", log)
	}
	if got.Notification == nil || got.Notification.ID != "log-1" {
		t.Errorf("response should carry the created log, got %+v", got.Notification)
	}
	if store.targetFor != testUserID {
		t.Errorf("target lookup must be scoped to %q, got %q", testUserID, store.targetFor)
	}
}

func TestDemoHandler_Create_InAppOnly_SkipsWhatsApp(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts",
		`{"property_id":"prop-1","alert_type":"heavy_rain","level":"medium","channels":["in_app"]}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got demoResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.WhatsApp != "off" || got.Notification != nil || len(logs.created) != 0 {
		t.Errorf("whatsapp off must not create a log; got %q, %+v", got.WhatsApp, got.Notification)
	}
	if len(store.created) != 1 {
		t.Errorf("the in-app alert is always created")
	}
}

func TestDemoHandler_Create_ProducerWithoutPhone_StillCreatesAlert(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("  ")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts", frostBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got demoResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.WhatsApp != "skipped_no_phone" || got.Notification != nil {
		t.Errorf("want skipped_no_phone and no notification, got %q, %+v", got.WhatsApp, got.Notification)
	}
	if len(logs.created) != 0 || len(store.created) != 1 {
		t.Errorf("want 0 logs and 1 alert, got %d and %d", len(logs.created), len(store.created))
	}
}

func TestDemoHandler_Create_PushStates(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"sent", nil, "sent"},
		{"unavailable", push.ErrUnavailable, "unavailable"},
		{"failed", errors.New("boom"), "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mux, _, _, sender := newDemoFixture("5581988887777")
			sender.err = tc.err

			rec := demoRequest(mux, http.MethodPost, "/demo/alerts",
				`{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["in_app","push"]}`)

			if rec.Code != http.StatusCreated {
				t.Fatalf("a push problem must not fail the request, got %d: %s", rec.Code, rec.Body.String())
			}
			var got demoResp
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if got.Push != tc.want {
				t.Errorf("want push=%q, got %q", tc.want, got.Push)
			}
			if sender.calls != 1 || sender.gotUser != testUserID {
				t.Errorf("want 1 send for %q, got %d for %q", testUserID, sender.calls, sender.gotUser)
			}
		})
	}
}

func TestDemoHandler_Create_ForeignProperty_Returns404(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts",
		`{"property_id":"someone-elses","alert_type":"frost","level":"critical","channels":["whatsapp"]}`)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
	if len(store.created) != 0 || len(logs.created) != 0 {
		t.Error("nothing may be created for a foreign property")
	}
}

func TestDemoHandler_Create_InvalidInput_Returns400(t *testing.T) {
	cases := map[string]string{
		"malformed json":   `{not json`,
		"unknown type":     `{"property_id":"prop-1","alert_type":"tornado","level":"critical","channels":[]}`,
		"low level":        `{"property_id":"prop-1","alert_type":"frost","level":"low","channels":[]}`,
		"unknown level":    `{"property_id":"prop-1","alert_type":"frost","level":"apocalypse","channels":[]}`,
		"unknown channel":  `{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["sms"]}`,
		"missing property": `{"alert_type":"frost","level":"critical","channels":[]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			mux, store, _, _ := newDemoFixture("5581988887777")

			rec := demoRequest(mux, http.MethodPost, "/demo/alerts", body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if len(store.created) != 0 {
				t.Error("nothing may be created for invalid input")
			}
		})
	}
}

func TestDemoHandler_Create_OversizedBody_Returns400(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")
	// Valid JSON prefix, then padding well past the body limit.
	body := `{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["in_app"],"pad":"` +
		strings.Repeat("a", 128<<10) + `"}`

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts", body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "invalid request body") {
		t.Errorf("want the invalid request body error, got %s", rec.Body.String())
	}
	if len(store.created) != 0 || len(logs.created) != 0 {
		t.Error("nothing may be created for an oversized body")
	}
}

func TestDemoHandler_Create_StoreError_Returns500(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")
	store.createErr = errors.New("db down")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts", frostBody)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(logs.created) != 0 {
		t.Error("no notification log may be written when the alert failed")
	}
}

func TestDemoHandler_Advance(t *testing.T) {
	mux, store, _, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/notifications/log-1/advance", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var log model.NotificationLog
	_ = json.Unmarshal(rec.Body.Bytes(), &log)
	if log.Status != model.NotificationStatusDelivered || store.advancedFor != testUserID {
		t.Errorf("unexpected advance result: %+v for %q", log, store.advancedFor)
	}

	rec = demoRequest(mux, http.MethodPost, "/demo/notifications/other/advance", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown log: want 404, got %d", rec.Code)
	}
}

func TestDemoHandler_Resolve_And_Clear(t *testing.T) {
	mux, store, _, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/resolve", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resolved":2`) {
		t.Fatalf("resolve: got %d %s", rec.Code, rec.Body.String())
	}
	if store.resolvedFor != testUserID {
		t.Errorf("resolve must be scoped to %q, got %q", testUserID, store.resolvedFor)
	}

	rec = demoRequest(mux, http.MethodDelete, "/demo/alerts", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":3`) {
		t.Fatalf("clear: got %d %s", rec.Code, rec.Body.String())
	}
	if store.clearedFor != testUserID {
		t.Errorf("clear must be scoped to %q, got %q", testUserID, store.clearedFor)
	}
}

func TestDemoHandler_WithoutUser_Returns401(t *testing.T) {
	mux, store, logs, sender := newDemoFixture("5581988887777")

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/demo/alerts", frostBody},
		{http.MethodPost, "/demo/notifications/log-1/advance", ""},
		{http.MethodPost, "/demo/resolve", ""},
		{http.MethodDelete, "/demo/alerts", ""},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: want 401, got %d", tc.method, tc.path, rec.Code)
		}
	}
	if len(store.created) != 0 || len(logs.created) != 0 || sender.calls != 0 || store.resolvedFor != "" || store.clearedFor != "" {
		t.Error("unauthenticated requests must have no side effects")
	}
}
