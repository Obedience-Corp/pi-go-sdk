package pi

import (
	"encoding/json"
	"strings"
)

// ModelInfo is one entry of pi's configured model catalog (the object pi
// documents as "Model"). Costs are US dollars per million tokens.
type ModelInfo struct {
	ID               string             `json:"id,omitempty"`
	Name             string             `json:"name,omitempty"`
	API              string             `json:"api,omitempty"`
	Provider         string             `json:"provider,omitempty"`
	BaseURL          string             `json:"baseUrl,omitempty"`
	Reasoning        bool               `json:"reasoning,omitempty"`
	Input            []string           `json:"input,omitempty"`
	Cost             *ModelCost         `json:"cost,omitempty"`
	ContextWindow    int                `json:"contextWindow,omitempty"`
	MaxTokens        int                `json:"maxTokens,omitempty"`
	Type             string             `json:"type,omitempty"`
	Compat           json.RawMessage    `json:"compat,omitempty"`
	InputLimits      json.RawMessage    `json:"inputLimits,omitempty"`
	ThinkingLevelMap map[string]*string `json:"thinkingLevelMap,omitempty"`
}

// ModelCost is the per-million-token price card.
type ModelCost struct {
	Input      float64         `json:"input,omitempty"`
	Output     float64         `json:"output,omitempty"`
	CacheRead  float64         `json:"cacheRead,omitempty"`
	CacheWrite float64         `json:"cacheWrite,omitempty"`
	Tiers      []ModelCostTier `json:"tiers,omitempty"`
}

// ModelCostTier is a conditional price tier (large-input pricing).
type ModelCostTier struct {
	InputTokensAbove int     `json:"inputTokensAbove,omitempty"`
	Input            float64 `json:"input,omitempty"`
	Output           float64 `json:"output,omitempty"`
	CacheRead        float64 `json:"cacheRead,omitempty"`
	CacheWrite       float64 `json:"cacheWrite,omitempty"`
}

// AvailableModels parses the get_available_models payload shape: an object
// wrapping a models array.
func parseModelsPayload(raw []byte) ([]ModelInfo, error) {
	var data struct {
		Models []ModelInfo `json:"models"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, &Error{Kind: KindProtocol, Message: "decoding model catalog", Err: err}
	}
	return data.Models, nil
}

// ModelByFuzzyID returns the first catalog model whose id or name matches
// case-insensitively, preferring an exact id match. It returns nil when
// nothing matches, so callers distinguish "not found" from query failure.
func ModelByFuzzyID(models []ModelInfo, want string) *ModelInfo {
	want = strings.ToLower(want)
	var fuzzy *ModelInfo
	for i := range models {
		m := &models[i]
		if strings.ToLower(m.ID) == want {
			return m
		}
		if fuzzy == nil && (strings.Contains(strings.ToLower(m.ID), want) ||
			strings.Contains(strings.ToLower(m.Name), want)) {
			fuzzy = m
		}
	}
	return fuzzy
}
