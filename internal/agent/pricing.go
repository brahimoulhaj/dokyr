package agent

import "strings"

type modelRate struct {
	prefix       string
	inPerM       float64 // USD per 1M uncached input tokens
	cachedInPerM float64 // USD per 1M cached input tokens (prompt cache read)
	outPerM      float64 // USD per 1M output (including thinking) tokens
}

// Built-in USD/1M token rates used when a provider (Gemini, OpenAI, Anthropic) does not
// return an exact cost field in its response. OpenRouter's reported usage.cost takes priority.
var modelRates = []modelRate{
	{"claude-opus-4", 15.0, 1.50, 75.0},
	{"claude-sonnet-4", 3.0, 0.30, 15.0},
	{"claude-3-7-sonnet", 3.0, 0.30, 15.0},
	{"claude-3-5-sonnet", 3.0, 0.30, 15.0},
	{"claude-3-5-haiku", 0.80, 0.08, 4.0},
	{"claude-haiku-4", 0.80, 0.08, 4.0},
	{"gpt-4o-mini", 0.15, 0.075, 0.60},
	{"gpt-4o", 2.50, 1.25, 10.0},
	{"gpt-4.1-mini", 0.40, 0.10, 1.60},
	{"gpt-4.1-nano", 0.10, 0.025, 0.40},
	{"gpt-4.1", 2.00, 0.50, 8.0},
	{"o3-mini", 1.10, 0.55, 4.40},
	{"o4-mini", 1.10, 0.275, 4.40},
	{"gemini-4-hydrogen", 1.50, 0.075, 7.50},
	{"gemini-4-carbon", 3.00, 0.15, 15.0},
	{"gemini-4-neon", 0.50, 0.025, 3.00},
	{"gemini-2.5-pro", 1.25, 0.125, 10.0},
	{"gemini-2.5-flash", 0.15, 0.015, 0.60},
	{"gemini-2.0-flash", 0.10, 0.025, 0.40},
	{"deepseek-r1", 0.55, 0.14, 2.19},
	{"deepseek-chat", 0.27, 0.07, 1.10},
	{"deepseek-v3", 0.27, 0.07, 1.10},
}

// EstimateCost returns an approximate USD cost accounting for prompt-cache discounts.
// inputTokens is the total input token count (including cachedTokens).
func EstimateCost(model string, inputTokens, cachedTokens, outputTokens int64) float64 {
	if inputTokens == 0 && outputTokens == 0 {
		return 0
	}
	if cachedTokens > inputTokens {
		cachedTokens = inputTokens
	}
	uncached := inputTokens - cachedTokens
	name := strings.ToLower(strings.TrimSpace(model))
	// Strip provider prefix like "anthropic/" or "openai/" from OpenRouter model IDs.
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	for _, r := range modelRates {
		if strings.Contains(name, r.prefix) {
			return (float64(uncached)*r.inPerM + float64(cachedTokens)*r.cachedInPerM + float64(outputTokens)*r.outPerM) / 1_000_000.0
		}
	}
	// Conservative default fallback ($1 / 1M uncached in, $0.10 / 1M cached in, $3 / 1M out).
	return (float64(uncached)*1.0 + float64(cachedTokens)*0.10 + float64(outputTokens)*3.0) / 1_000_000.0
}
