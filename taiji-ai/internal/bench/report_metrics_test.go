package bench

import (
	"strings"
	"testing"
)

func TestComputeMedianTurnsAndFormatTableIncludesCostMetrics(t *testing.T) {
	results := []TaskResult{
		{TaskID: "a", Steps: 3, Turns: 4, Passed: true, FailureMode: FailureNone, CachedInputTokens: 1000, UncachedInputTokens: 500, OutputTokens: 200, EstimatedCostUSD: 0.012},
		{TaskID: "b", Steps: 6, Turns: 8, Passed: true, FailureMode: FailureNone, CachedInputTokens: 2000, UncachedInputTokens: 600, OutputTokens: 300, EstimatedCostUSD: 0.025},
		{TaskID: "c", Steps: 2, Turns: 2, Passed: false, FailureMode: FailureVerify, CachedInputTokens: 500, UncachedInputTokens: 400, OutputTokens: 100, EstimatedCostUSD: 0.008},
	}
	if got := computeMedianTurns(results); got != 4.0 {
		t.Fatalf("median turns=%v, want 4.0", got)
	}
	even := results[:2]
	if got := computeMedianTurns(even); got != 6.0 {
		t.Fatalf("even median turns=%v, want 6.0", got)
	}

	r := &Report{
		ProviderID:               "mock",
		ProfileTier:              "frontier_chat",
		Total:                    3,
		Passed:                   2,
		PassRate:                 2.0 / 3.0,
		MedianTurns:              4.0,
		TotalWallClockMs:         1234,
		TotalCachedInputTokens:   3500,
		TotalUncachedInputTokens: 1500,
		TotalOutputTokens:        600,
		TotalEstimatedCostUSD:    0.045,
		Results:                  results,
	}
	table := r.FormatTable()
	for _, want := range []string{"Median turns: 4.0", "cached_in=3500", "uncached_in=1500", "out=600", "Cost: $0.0450"} {
		if !strings.Contains(table, want) {
			t.Fatalf("FormatTable missing %q:\n%s", want, table)
		}
	}
}
