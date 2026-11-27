package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/GuilhermePain/agrolang-api/internal/model"
)

const (
	// maxPushBodyBytes caps the subscription payload; real ones are ~600 bytes.
	maxPushBodyBytes = 8 << 10
)

// pushHosts are the browser vendors' push services. The API posts to whatever
// endpoint it stores, so anything else is rejected (SSRF).
var pushHosts = []string{
	"fcm.googleapis.com",
	"android.googleapis.com",
	".push.services.mozilla.com",
	".push.apple.com",
	".notify.windows.com",
}

type PushStore interface {
	Save(ctx context.Context, userID string, s model.PushSubscription) error
	Delete(ctx context.Context, userID, endpoint string) error
}

// PushHandler manages the logged-in user's Web Push subscriptions. Mount it
// behind RequireSession.
type PushHandler struct {
	store     PushStore
	publicKey string
}

// NewPushHandler takes the VAPID public key; empty means push is disabled.
func NewPushHandler(store PushStore, publicKey string) *PushHandler {
	return &PushHandler{store: store, publicKey: publicKey}
}

func (h *PushHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /push/public-key", h.key)
	mux.HandleFunc("POST /push/subscriptions", h.subscribe)
	mux.HandleFunc("DELETE /push/subscriptions", h.unsubscribe)
}

// pushSubscriptionRequest mirrors the browser's PushSubscription.toJSON().
type pushSubscriptionRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func (h *PushHandler) key(w http.ResponseWriter, r *http.Request) {
	if h.publicKey == "" {
		writeError(w, http.StatusServiceUnavailable, "push not configured")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"public_key": h.publicKey})
}

func (h *PushHandler) subscribe(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}
	req, ok := decodePushRequest(w, r)
	if !ok {
		return
	}

	fields := map[string]string{}
	if !validPushEndpoint(req.Endpoint) {
		fields["endpoint"] = "invalid"
	}
	// An uncompressed P-256 point and a 16-byte secret (RFC 8291).
	if !validPushKey(req.Keys.P256dh, 65) {
		fields["p256dh"] = "invalid"
	}
	if !validPushKey(req.Keys.Auth, 16) {
		fields["auth"] = "invalid"
	}
	if len(fields) > 0 {
		writeFieldErrors(w, http.StatusBadRequest, "invalid push subscription", fields)
		return
	}

	sub := model.PushSubscription{Endpoint: req.Endpoint, P256dh: req.Keys.P256dh, Auth: req.Keys.Auth}
	if err := h.store.Save(r.Context(), user.ID, sub); err != nil {
		log.Printf("handler: save push subscription: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to save subscription")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *PushHandler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}
	req, ok := decodePushRequest(w, r)
	if !ok {
		return
	}
	if err := h.store.Delete(r.Context(), user.ID, req.Endpoint); err != nil {
		log.Printf("handler: delete push subscription: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to delete subscription")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodePushRequest(w http.ResponseWriter, r *http.Request) (pushSubscriptionRequest, bool) {
	var req pushSubscriptionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPushBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	return req, true
}

func validPushEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, allowed := range pushHosts {
		if host == allowed || (strings.HasPrefix(allowed, ".") && strings.HasSuffix(host, allowed)) {
			return true
		}
	}
	return false
}

func validPushKey(value string, size int) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(value, "="))
	return err == nil && len(b) == size
}
