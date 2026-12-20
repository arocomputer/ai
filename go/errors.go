package ai

import (
	"errors"
	"regexp"
	"time"
)

// Error is a provider or transport failure. Local transport failures use
// Status 0. A failure reported inside an HTTP 200 stream uses Status 200.
// Message never quotes the provider, so it is safe to log.
type Error struct {
	Message string
	Status  int
	Code    string
	// Detail is the provider's own explanation. It can echo the prompt, so
	// treat it as untrusted and private.
	Detail string
	// Wait is how long the provider asked to wait, from Retry-After.
	Wait *time.Duration
}

func (e *Error) Error() string { return e.Message }

var identifier = regexp.MustCompile(`^[\w.-]{1,64}$`)

// failed describes a provider failure without quoting its explanation. The code appears
// only when it looks like an identifier.
func failed(summary string, status int, code, detail string) *Error {
	e := &Error{Message: summary, Status: status, Code: code, Detail: detail}
	if identifier.MatchString(code) {
		e.Message += " (" + code + ")"
	}
	return e
}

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
	return e.Code == "context_length_exceeded" || e.Status == 400 && overflow.MatchString(first(e.Detail, e.Message))
}
