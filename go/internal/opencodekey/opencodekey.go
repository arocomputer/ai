// Package opencodekey rejects unusable OpenCode Go credentials.
package opencodekey

import (
	"context"
	"errors"
	"strings"

	"aro.computer/ai/internal/js"
)

// Check rejects a missing or malformed OpenCode Go credential before
// the user's prompt is sent anywhere.
func Check(key string) error {
	if js.Blank(key) {
		return errors.New("ai: missing OpenCode Go key")
	}
	if strings.ContainsFunc(key, func(r rune) bool { return r < '!' || r > '~' }) {
		return errors.New("ai: invalid OpenCode Go key")
	}
	return nil
}

// Func applies Check to every credential a supplier returns.
func Func(supplier func(context.Context, bool) (string, error)) func(context.Context, bool) (string, error) {
	return func(ctx context.Context, renew bool) (string, error) {
		key, err := supplier(ctx, renew)
		if err == nil {
			err = Check(key)
		}
		return key, err
	}
}
