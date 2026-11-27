package model

// PushSubscription is what a browser hands out when it opts in to Web Push.
type PushSubscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}
