package ai

import (
	"errors"
	"regexp"
	"time"
)

// Error is a provider or transport failure. Local transport failures use
// Status 0. A failure reported inside an HTTP 200 stream uses Status 200.
// Message may quote the provider's own error text, which can echo request
// content. Log Status and Code, and treat Message as untrusted.
type Error struct {
	Message string
	Status  int
	Code    string
	// RetryAfter is how long the provider asked to wait, from Retry-After.
	RetryAfter *time.Duration
}

func (e *Error) Error() string { return e.Message }

// invalid reports a stream that completed but broke the turn contract.
func invalid(message string) *Error {
	return &Error{Message: message, Status: 200, Code: "invalid_turn"}
}

func exceeded(kind string) *Error {
	return &Error{Message: "provider " + kind + " byte limit exceeded", Code: kind + "_limit"}
}

func interrupted() *Error {
	return &Error{Message: "the response stream ended before the response completed", Code: "stream_interrupted"}
}

var overflow = regexp.MustCompile(`(?i)\bmaximum context length\b|\bcontext (?:length|window) (?:is )?exceeded\b` +
	`|\bexceeds? (?:the )?(?:model['’]s )?(?:maximum )?context (?:length|window)\b` +
	`|\b(?:input|prompt|conversation|messages?) (?:is |are )?too long\b` +
	`|\btoo many tokens (?:in|for) (?:the )?(?:prompt|input|conversation)\b`)

// Overflowed reports whether err says the conversation no longer fits the
// model's context window.
func Overflowed(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code == "context_length_exceeded" || e.Status == 400 && overflow.MatchString(e.Message)
}
