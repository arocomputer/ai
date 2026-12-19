package ai

import (
	"encoding/json"
	"math"
)

// Cost is an estimate in USD for the text tokens of one turn, by component.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// ratesFor picks the price tier for an input size. It returns false when the
// prices can't be applied to flat text tokens, such as a separate reasoning rate.
func ratesFor(price any, input int64) (any, bool) {
	flat := func(rates any) bool {
		return absent(at(rates, "reasoning")) || same(at(rates, "reasoning"), at(rates, "output"))
	}
	if !flat(price) {
		return nil, false
	}
	rates := price
	if tiers := at(price, "tiers"); tiers != undef {
		list, ok := tiers.([]any)
		if !ok || len(list) == 0 {
			return nil, false
		}
		threshold := int64(0)
		seen := map[int64]bool{}
		for _, tier := range list {
			bound, isObject := at(tier, "tier").(obj)
			size, ok := safeInt(at(bound, "size"))
			if _, tierIsObject := tier.(obj); !tierIsObject || !isObject || bound["type"] != "context" || !ok || size < 1 || seen[size] {
				return nil, false
			}
			seen[size] = true
			if input > size && size > threshold {
				threshold, rates = size, tier
			}
		}
	} else if over := at(price, "context_over_200k"); input > 200_000 && over != undef {
		if _, ok := over.(obj); !ok {
			return nil, false
		}
		rates = over
	}
	return rates, flat(rates)
}

// CostBreakdown estimates what the turn's text tokens cost under the model's
// catalog prices. It returns false when usage or a needed rate is unknown,
// which is different from a free turn.
func (m Model) CostBreakdown(turn Response) (Cost, bool) {
	price, ok := parseValue(m.Cost)
	usage := turn.Usage
	if !turn.UsageKnown || !ok || price == nil {
		return Cost{}, false
	}
	for _, n := range []int64{usage.Input, usage.Output, usage.Cached, usage.CacheWrite} {
		if n < 0 || n > maxSafe {
			return Cost{}, false
		}
	}
	rates, ok := ratesFor(price, usage.Input)
	if !ok {
		return Cost{}, false
	}
	amounts := []int64{usage.Input - usage.Cached - usage.CacheWrite, usage.Output, usage.Cached, usage.CacheWrite}
	var costs [4]float64
	total := 0.0
	for i, name := range []string{"input", "output", "cache_read", "cache_write"} {
		n := amounts[i]
		if n < 0 {
			return Cost{}, false
		}
		if n == 0 {
			continue
		}
		number, ok := at(rates, name).(json.Number)
		rate, err := number.Float64()
		if !ok || err != nil || rate < 0 || math.IsInf(rate, 0) {
			return Cost{}, false
		}
		// The explicit conversions keep each product and sum a separate
		// rounding step, as in JavaScript.
		costs[i] = float64(float64(n) * rate)
		total = float64(total + costs[i])
	}
	if math.IsInf(total, 0) {
		return Cost{}, false
	}
	return Cost{Input: costs[0] / 1e6, Output: costs[1] / 1e6, CacheRead: costs[2] / 1e6, CacheWrite: costs[3] / 1e6, Total: total / 1e6}, true
}

// EstimateCost is the total of CostBreakdown.
func (m Model) EstimateCost(turn Response) (float64, bool) {
	cost, ok := m.CostBreakdown(turn)
	return cost.Total, ok
}
