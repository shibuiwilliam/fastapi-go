// Package responses is a fixture implementation package below core.
package responses

import "errors"

// Responder writes a response (Starlette's Response).
type Responder interface {
	// Write sends the response.
	Write(body []byte) error
}

// JSONResponse is a Responder that sends JSON (JSONResponse).
type JSONResponse struct {
	// Status is the HTTP status code.
	Status int
}

// Write implements Responder.
func (r *JSONResponse) Write(body []byte) error { return nil }

// ErrClientDisconnect reports that the client went away.
var ErrClientDisconnect = errors.New("client disconnected")

// Mode selects a behavior.
type Mode string

// The modes.
const (
	ModeA Mode = "a"
	ModeB Mode = "b"
)
