package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/notifier"
	"github.com/GuilhermePain/agrolang-api/internal/push"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
	"github.com/GuilhermePain/agrolang-api/internal/service/risk"
)

const (
	channelInApp    = "in_app"
	channelWhatsApp = "whatsapp"
	channelPush     = "push"

	demoAlertDuration = 48 * time.Hour

	// maxDemoBodyBytes caps POST /demo/alerts; the real payload is ~150 bytes.
	maxDemoBodyBytes = 64 << 10
)

var demoAlertTypes = map[string]risk.Alert{
	string(risk.AlertSevereWaterStress): risk.AlertSevereWaterStress,
	string(risk.AlertFrost):             risk.AlertFrost,
	string(risk.AlertHeatWave):          risk.AlertHeatWave,
	string(risk.AlertHeavyRain):         risk.AlertHeavyRain,
}

var demoLevels = map[string]risk.Level{
	string(risk.LevelMedium):   risk.LevelMedium,
	string(risk.LevelCritical): risk.LevelCritical,
}

type DemoStore interface {
	TargetForUser(ctx context.Context, propertyID, userID string) (repository.DemoTarget, error)
	CreateAlert(ctx context.Context, a model.Alert) (model.Alert, error)
	AdvanceLogForUser(ctx context.Context, logID, userID string) (model.NotificationLog, error)
	ResolveForUser(ctx context.Context, userID string) (int, error)
	ClearForUser(ctx context.Context, userID string) (int, error)
}

// DemoLogCreator writes the WhatsApp audit log; NotificationRepository
// already satisfies it.
type DemoLogCreator interface {
	Create(ctx context.Context, n model.NotificationLog) (model.NotificationLog, error)
}

// DemoHandler powers the pitch alert generator. It writes through the same
// tables as the real pipeline (alerts flagged is_demo, notification_logs)
// so the app reacts exactly as it would in production. Nothing is sent to
// WhatsApp. Mount it behind RequireSession.
type DemoHandler struct {
	store  DemoStore
	logs   DemoLogCreator
	pusher push.Sender
}

func NewDemoHandler(store DemoStore, logs DemoLogCreator, pusher push.Sender) *DemoHandler {
	return &DemoHandler{store: store, logs: logs, pusher: pusher}
}

func (h *DemoHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /demo/alerts", h.create)
	mux.HandleFunc("DELETE /demo/alerts", h.clear)
	mux.HandleFunc("POST /demo/resolve", h.resolve)
	mux.HandleFunc("POST /demo/notifications/{id}/advance", h.advance)
}

type createDemoAlertRequest struct {
	PropertyID string   `json:"property_id"`
	AlertType  string   `json:"alert_type"`
	Level      string   `json:"level"`
	Channels   []string `json:"channels"`
}

type demoAlertResponse struct {
	Alert        model.Alert            `json:"alert"`
	Notification *model.NotificationLog `json:"notification"`
	Message      string                 `json:"message"`
	// WhatsApp is "off", "sent" or "skipped_no_phone".
	WhatsApp string `json:"whatsapp"`
	// Push is "off", "sent", "no_devices", "unavailable" or "failed".
	Push string `json:"push"`
}

func (h *DemoHandler) create(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	var req createDemoAlertRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDemoBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	alertType, level, channels, fields := validateDemoRequest(req)
	if len(fields) > 0 {
		writeFieldErrors(w, http.StatusBadRequest, "invalid demo alert", fields)
		return
	}

	target, err := h.store.TargetForUser(r.Context(), req.PropertyID, user.ID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "property not found")
		return
	}
	if err != nil {
		log.Printf("handler: demo load property: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to load property")
		return
	}

	start := time.Now()
	end := start.Add(demoAlertDuration)
	message := notifier.BuildMessage(risk.Result{Level: level, Alert: alertType, PeriodStart: start, PeriodEnd: end}, start, end)

	created, err := h.store.CreateAlert(r.Context(), model.Alert{
		PropertyID:  target.PropertyID,
		Level:       string(level),
		AlertType:   string(alertType),
		PeriodStart: start,
		PeriodEnd:   end,
	})
	if err != nil {
		log.Printf("handler: demo create alert: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to create alert")
		return
	}

	resp := demoAlertResponse{Alert: created, Message: message, WhatsApp: "off", Push: "off"}

	if channels[channelWhatsApp] {
		if strings.TrimSpace(target.Phone) == "" {
			resp.WhatsApp = "skipped_no_phone"
		} else {
			propertyID := target.PropertyID
			entry, err := h.logs.Create(r.Context(), model.NotificationLog{
				AlertID:    &created.ID,
				ProducerID: target.ProducerID,
				PropertyID: &propertyID,
				Phone:      target.Phone,
				Message:    message,
				Status:     model.NotificationStatusSent,
			})
			if err != nil {
				log.Printf("handler: demo create notification log: %v", err)
				writeError(w, http.StatusInternalServerError, "failed to create notification log")
				return
			}
			resp.Notification = &entry
			resp.WhatsApp = "sent"
		}
	}

	if channels[channelPush] {
		title, body, _ := strings.Cut(message, "\n")
		switch err := h.pusher.Send(r.Context(), user.ID, title, body); {
		case err == nil:
			resp.Push = "sent"
		case errors.Is(err, push.ErrUnavailable):
			resp.Push = "unavailable"
		case errors.Is(err, push.ErrNoDevices):
			resp.Push = "no_devices"
		default:
			log.Printf("handler: demo push: %v", err)
			resp.Push = "failed"
		}
	}

	writeJSON(w, http.StatusCreated, resp)
}

func validateDemoRequest(req createDemoAlertRequest) (risk.Alert, risk.Level, map[string]bool, map[string]string) {
	fields := map[string]string{}

	if strings.TrimSpace(req.PropertyID) == "" {
		fields["property_id"] = "required"
	}
	alertType, ok := demoAlertTypes[req.AlertType]
	if !ok {
		fields["alert_type"] = "invalid"
	}
	level, ok := demoLevels[req.Level]
	if !ok {
		fields["level"] = "invalid"
	}

	channels := make(map[string]bool, len(req.Channels))
	for _, c := range req.Channels {
		switch c {
		case channelInApp, channelWhatsApp, channelPush:
			channels[c] = true
		default:
			fields["channels"] = "invalid"
		}
	}
	return alertType, level, channels, fields
}

func (h *DemoHandler) advance(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	entry, err := h.store.AdvanceLogForUser(r.Context(), r.PathValue("id"), user.ID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "notification not found or already read")
		return
	}
	if err != nil {
		log.Printf("handler: demo advance notification: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to advance notification")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (h *DemoHandler) resolve(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	n, err := h.store.ResolveForUser(r.Context(), user.ID)
	if err != nil {
		log.Printf("handler: demo resolve alerts: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to resolve demo alerts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"resolved": n})
}

func (h *DemoHandler) clear(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	n, err := h.store.ClearForUser(r.Context(), user.ID)
	if err != nil {
		log.Printf("handler: demo clear alerts: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to clear demo alerts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}
