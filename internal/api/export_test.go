package api

import "time"

// WithDeadlines exposes withDeadlines to the external tests.
var WithDeadlines = withDeadlines

// SetPingEvery shortens the WebSocket check for a test.
func SetPingEvery(d time.Duration) (restore func()) {
	old := pingEvery
	pingEvery = d
	return func() { pingEvery = old }
}

// SetBodyTimeout shortens the request body deadline for a test.
func SetBodyTimeout(d time.Duration) (restore func()) {
	old := bodyTimeout
	bodyTimeout = d
	return func() { bodyTimeout = old }
}
