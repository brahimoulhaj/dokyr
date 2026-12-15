package agent

import "strings"

type modelRate struct {
	prefix  string
	inPerM  float64 // USD per 1M input tokens
	outPerM float64 // USD per 1M output tokens
}

// Built-in approximate USD/1M token rates used when a provider (like OpenAI, Anthropic, or Gemini)
// does not return an exact cost field in the response. OpenRouter's reported usage.cost takes priority.
var modelRates = []modelRate{
	{"claude-opus-4", 15.0, 75.0},
	{"claude-sonnet-4", 3.0, 15.0},
	{"claude-3-7-sonnet", 3.0, 15.0},
	{"claude-3-5-sonnet", 3.0, 15.0},
	{"claude-3-5-haiku", 0.8, 4.0},
	{"claude-haiku-4", 0.8, 4.0},
	{"gpt-4o-mini", 0.15, 0.60},
	{"gpt-4o", 2.5, 10.0},
	{"gpt-4.1-mini", 0.40, 1.60},
	{"gpt-4.1-nano", 0.10, 0.40},
	{"gpt-4.1", 2.0, 8.0},
	{"o3-mini", 1.10, 4.40},
	{"o4-mini", 1.10, 4.40},
	{"gemini-4-hydrogen", 0.20, 1.20},
	{"gemini-4-carbon", 2.00, 12.0},
	{"gemini-4-neon", 0.50, 3.00},
	{"gemini-2.5-pro", 1.25, 10.0},
	{"gemini-2.5-flash", 0.15, 0.60},
	{"gemini-2.0-flash", 0.10, 0.40},
	{"deepseek-r1", 0.55, 2.19},
	{"deepseek-chat", 0.27, 1.10},
	{"deepseek-v3", 0.27, 1.10},
}

// EstimateCost returns an approximate USD cost for the given model and token counts.
func EstimateCost(model string, inputTokens, outputTokens int64) float64 {
	if inputTokens == 0 && outputTokens == 0 {
		return 0
	}
	name := strings.ToLower(strings.TrimSpace(model))
	// Strip provider prefix like "anthropic/" or "openai/" from OpenRouter model IDs.
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	for _, r := range modelRates {
		if strings.Contains(name, r.prefix) {
			return (float64(inputTokens)*r.inPerM + float64(outputTokens)*r.outPerM) / 1_000_000.0
		}
	}
	// Conservative default fallback ($1 / 1M input, $3 / 1M output) so unknown models still
	// accumulate spend against budgets instead of reporting $0.
	return (float64(inputTokens)*1.0 + float64(outputTokens)*3.0) / 1_000_000.0
}
