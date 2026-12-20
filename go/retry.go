package ai

import (
	"context"
	"errors"
	"math/rand/v2"
	"regexp"
	"strings"
	"time"
)

// RetryPolicy bounds retries. Budget is how long they may take in total. Slow
// is how long a failed attempt may run and still be retried. Zero fields use
// 60 seconds, 20 seconds and 4 attempts.
type RetryPolicy struct {
	Budget      time.Duration
	Slow        time.Duration
	MaxAttempts int
}

type retrying struct {
	provider Provider
	policy   RetryPolicy
}

// WithRetries wraps a provider for callers that can replay an entire turn. It
// honors Retry-After within the budget and never retries once text has
// reached OnText.
func WithRetries(provider Provider, policy RetryPolicy) (Provider, error) {
	if policy.Budget < 0 || policy.Slow < 0 || policy.MaxAttempts < 0 {
		return nil, errors.New("ai: invalid retry policy")
	}
	if policy.Budget == 0 {
		policy.Budget = time.Minute
	}
	if policy.Slow == 0 {
		policy.Slow = 20 * time.Second
	}
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 4
	}
	return retrying{provider, policy}, nil
}

func (r retrying) Complete(ctx context.Context, req Request) (Response, error) {
	start := time.Now()
	delivered := false
	input := req
	if onText := req.OnText; onText != nil {
		input.OnText = func(delta string) {
			delivered = true
			onText(delta)
		}
	}
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		began := time.Now()
		reply, err := r.provider.Complete(ctx, input)
		if err == nil {
			return reply, nil
		}
		var failure *Error
		if attempt >= r.policy.MaxAttempts || delivered || !errors.As(err, &failure) || !transient(failure) || ctx.Err() != nil {
			return Response{}, err
		}
		wait := 30 * time.Second
		if attempt <= 5 {
			wait = time.Second << (attempt - 1)
		}
		// Spread out our own backoff so clients that failed together don't return together.
		wait = wait/2 + rand.N(wait/2)
		if failure.RetryAfter != nil {
			wait = *failure.RetryAfter
		}
		if time.Since(began) > r.policy.Slow || wait > r.policy.Budget-time.Since(start) {
			return Response{}, err
		}
		if req.OnRetry != nil {
			req.OnRetry(RetryEvent{Attempt: attempt, Delay: wait, Status: failure.Status, Code: failure.Code})
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return Response{}, ctx.Err()
		}
		if time.Since(start) > r.policy.Budget {
			return Response{}, err
		}
	}
}

var transientCode = regexp.MustCompile(`(?i)overloaded|server_error|rate_limit|timeout`)

// transient decides whether replaying the turn could help. Stream errors can
// arrive after HTTP 200, where only some provider codes are temporary.
func transient(e *Error) bool {
	switch {
	case strings.HasSuffix(e.Code, "_limit") && e.Status == 0:
		return false
	case strings.HasPrefix(e.Code, "subscription_sharing_"):
		return strings.HasSuffix(e.Code, "_unavailable")
	case e.Code == "insufficient_quota" || e.Code == "billing_hard_limit_reached":
		return false
	case e.Status == 200:
		return transientCode.MatchString(e.Code)
	}
	return e.Status == 0 || e.Status == 408 || e.Status == 429 || e.Status >= 500
}
