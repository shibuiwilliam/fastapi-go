package wsproto

import (
	"errors"
	"fmt"
)

// Close status codes (RFC 6455 section 7.4.1, plus the IANA registrations
// 1012 to 1014).
const (
	CloseNormal             = 1000
	CloseGoingAway          = 1001
	CloseProtocolError      = 1002
	CloseUnsupportedData    = 1003
	CloseNoStatus           = 1005 // never sent on the wire
	CloseAbnormal           = 1006 // never sent on the wire
	CloseInvalidPayload     = 1007
	ClosePolicyViolation    = 1008
	CloseMessageTooBig      = 1009
	CloseMandatoryExtension = 1010
	CloseInternalError      = 1011
	CloseServiceRestart     = 1012
	CloseTryAgainLater      = 1013
	CloseBadGateway         = 1014
	CloseTLSHandshake       = 1015 // never sent on the wire
)

// Errors returned by Conn methods.
var (
	// ErrClosed is returned when the connection is closed or closing for
	// writes. uvicorn raises ClientDisconnected in the same situation.
	ErrClosed = errors.New("wsproto: connection closed")
	// ErrCloseTimeout is returned by Close when the peer did not echo the
	// close frame within Options.CloseTimeout (the transport is closed anyway).
	ErrCloseTimeout = errors.New("wsproto: timed out waiting for the peer's close frame")
	// ErrInvalidCloseCode is returned by Close for status codes that must not
	// be sent (0-999, 1004, 1005, 1006, 1015, 1016-2999, 5000+).
	ErrInvalidCloseCode = errors.New("wsproto: invalid close status code")
	// ErrCloseReasonTooLong is returned by Close when the reason does not fit
	// in a control frame (123 bytes).
	ErrCloseReasonTooLong = errors.New("wsproto: close reason longer than 123 bytes")
	// ErrControlTooLong is returned when a ping payload exceeds 125 bytes.
	ErrControlTooLong = errors.New("wsproto: control frame payload longer than 125 bytes")
	// ErrPingInFlight is returned by Ping when a ping with the same payload
	// is still waiting for its pong.
	ErrPingInFlight = errors.New("wsproto: ping with this payload already in flight")
	// ErrMessageTooBig may be returned by Extension.Decode when the decoded
	// message exceeds the size limit; the connection is failed with 1009.
	ErrMessageTooBig = errors.New("wsproto: message too big")
)

// CloseError describes why a connection ended. ReadMessage returns it when
// the peer sent a close frame (Local false), when the local side detected a
// protocol violation or timeout and closed the connection (Local true), or
// when the transport failed without a close handshake (Code 1006, Err set).
type CloseError struct {
	// Code is the status code: the peer's code, 1005 when the peer sent none,
	// 1006 when the transport was lost, or the code this side sent.
	Code   int
	Reason string
	// Local reports that this side decided to close (protocol error, message
	// too big, keepalive timeout).
	Local bool
	// Err is the underlying I/O error for 1006.
	Err error
}

// Error implements error.
func (e *CloseError) Error() string {
	s := fmt.Sprintf("websocket: close %d", e.Code)
	if e.Reason != "" {
		s += " (" + e.Reason + ")"
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

// Unwrap returns the underlying I/O error, if any.
func (e *CloseError) Unwrap() error { return e.Err }

func protoErr(code int, reason string) error {
	return &CloseError{Code: code, Reason: reason, Local: true}
}

// validCloseCode reports whether code may appear in a close frame.
func validCloseCode(code int) bool {
	return code >= 1000 && code <= 1003 || code >= 1007 && code <= 1014 || code >= 3000 && code <= 4999
}
