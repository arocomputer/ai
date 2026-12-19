package ai

import (
	"context"
	"errors"
	"strings"
)

// checkGoKey rejects a missing or malformed OpenCode Go credential before
// the user's prompt is sent anywhere.
func checkGoKey(key string) error {
	if blank(key) {
		return errors.New("ai: missing OpenCode Go key")
	}
	if strings.ContainsFunc(key, func(r rune) bool { return r < '!' || r > '~' }) {
		return errors.New("ai: invalid OpenCode Go key")
	}
	return nil
}

// goKeyFunc applies checkGoKey to every credential a supplier returns.
func goKeyFunc(supplier func(context.Context, bool) (string, error)) func(context.Context, bool) (string, error) {
	return func(ctx context.Context, renew bool) (string, error) {
		key, err := supplier(ctx, renew)
		if err == nil {
			err = checkGoKey(key)
		}
		return key, err
	}
}
