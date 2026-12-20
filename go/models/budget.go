package models

import (
	"errors"

	"aro.computer/ai/internal/js"
)

// TokenLimits holds the token limits a catalog or a server reports. A nil
// field is unknown, which is different from zero.
type TokenLimits struct {
	Context *int64 `json:"context,omitempty"`
	Input   *int64 `json:"input,omitempty"`
	Output  *int64 `json:"output,omitempty"`
}

// TokenNeed holds counts supplied by the caller. Ai never estimates tokens
// from characters or text.
type TokenNeed struct {
	// Input is the prompt tokens counted by the caller. Nil when unknown.
	Input *int64
	// Output is the reply tokens to request, matching Turn.MaxTokens.
	Output int64
	// Reserve is context to keep free, for example for a follow-up turn.
	Reserve int64
}

// TokenBudget is the headroom left under every reported limit.
type TokenBudget struct {
	// Input is how many more prompt tokens fit. Nil when no known limit bounds input.
	Input *int64 `json:"input,omitempty"`
	// Output is how many more reply tokens fit beyond the requested output.
	// Nil when no known limit bounds output.
	Output *int64 `json:"output,omitempty"`
	// Fits is true when the request fits every reported limit, false when
	// one is exceeded and nil when that can't be known.
	Fits *bool `json:"fits,omitempty"`
	// Exceeded lists the reported limits exceeded, in the order context, input, output.
	Exceeded []string `json:"exceeded"`
}

func smaller(a, b *int64) *int64 {
	if a == nil || b != nil && *b < *a {
		return b
	}
	return a
}

// Budget computes token headroom from caller-supplied counts. Missing limits
// or a missing input count leave the affected headroom nil instead of guessing.
func (limits TokenLimits) Budget(need TokenNeed) (TokenBudget, error) {
	for _, n := range []*int64{limits.Context, limits.Input, limits.Output, need.Input, &need.Output, &need.Reserve} {
		if n != nil && (*n < 0 || *n > js.MaxSafe) {
			return TokenBudget{}, errors.New("ai: invalid token count or limit")
		}
	}
	input := int64(0)
	if need.Input != nil {
		input = *need.Input
	}
	sum := input + need.Output + need.Reserve
	room := func(limit *int64, used int64) *int64 {
		if limit == nil {
			return nil
		}
		left := max(0, *limit-used)
		return &left
	}
	budget := TokenBudget{Exceeded: []string{}}
	if limits.Context != nil && sum > *limits.Context {
		budget.Exceeded = append(budget.Exceeded, "context")
	}
	if limits.Input != nil && need.Input != nil && input > *limits.Input {
		budget.Exceeded = append(budget.Exceeded, "input")
	}
	if limits.Output != nil && need.Output > *limits.Output {
		budget.Exceeded = append(budget.Exceeded, "output")
	}
	contextRoom := room(limits.Context, sum)
	if need.Input != nil {
		budget.Input = smaller(room(limits.Input, input), contextRoom)
	}
	budget.Output = smaller(room(limits.Output, need.Output), contextRoom)
	if limits.Context != nil && need.Input == nil && (budget.Output == nil || *budget.Output != 0) {
		budget.Output = nil
	}
	if fits := len(budget.Exceeded) == 0; !fits || limits.Context != nil && need.Input != nil {
		budget.Fits = &fits
	}
	return budget, nil
}
