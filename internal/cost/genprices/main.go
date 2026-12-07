package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/cost"
)

const (
	defaultSource  = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"
	perMillion     = 1e6
	fetchTimeout   = 60 * time.Second
	sourceRefStart = "litellm:"
)

var (
	pricedProviders = map[string]bool{"anthropic": true, "openai": true}
	pricedModes     = map[string]bool{"chat": true, "responses": true}
)

type litellmEntry struct {
	Provider             string   `json:"litellm_provider"`
	Mode                 string   `json:"mode"`
	Input                *float64 `json:"input_cost_per_token"`
	Output               *float64 `json:"output_cost_per_token"`
	CacheCreation        *float64 `json:"cache_creation_input_token_cost"`
	CacheCreationAbove1h *float64 `json:"cache_creation_input_token_cost_above_1hr"`
	CacheRead            *float64 `json:"cache_read_input_token_cost"`
	MaxInputTokens       *float64 `json:"max_input_tokens"`
	MaxTokens            *float64 `json:"max_tokens"`
}

type overrideRow struct {
	Model          string   `json:"model"`
	Provider       string   `json:"provider"`
	Input          *float64 `json:"input"`
	Output         *float64 `json:"output"`
	CacheWrite5m   *float64 `json:"cache_write_5m"`
	CacheWrite1h   *float64 `json:"cache_write_1h"`
	CacheRead      *float64 `json:"cache_read"`
	FastMultiplier *float64 `json:"fast_multiplier"`
	ContextWindow  *int     `json:"context_window"`
	SourceRef      string   `json:"source_ref"`
}

type overrides struct {
	Required []string      `json:"required"`
	Rows     []overrideRow `json:"rows"`
}

func main() {
	source := flag.String("src", defaultSource, "LiteLLM price list URL or local file")
	overridesPath := flag.String("overrides", "internal/cost/price_overrides.json", "checked-in overrides")
	out := flag.String("out", "internal/cost/prices.json", "output file")
	flag.Parse()
	if err := run(*source, *overridesPath, *out); err != nil {
		fmt.Fprintln(os.Stderr, "genprices:", err)
		os.Exit(1)
	}
}

func run(source, overridesPath, out string) error {
	raw, err := load(source)
	if err != nil {
		return err
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return fmt.Errorf("parse %s: %w", source, err)
	}
	rows := map[string]cost.PriceRow{}
	for key, rawEntry := range entries {
		var entry litellmEntry
		if json.Unmarshal(rawEntry, &entry) != nil {
			continue
		}
		if row, ok := fromLiteLLM(key, entry); ok {
			rows[row.Model] = row
		}
	}
	extra, err := readOverrides(overridesPath)
	if err != nil {
		return err
	}
	for _, override := range extra.Rows {
		if override.SourceRef == "" {
			return fmt.Errorf("override %q has no source_ref", override.Model)
		}
		row := apply(rows[override.Model], override)
		if row.Input <= 0 && row.Output <= 0 {
			return fmt.Errorf("override %q leaves the model without input or output prices", override.Model)
		}
		rows[override.Model] = row
	}
	var missing []string
	for _, required := range append(extra.Required, cost.DefaultModel) {
		if _, ok := rows[required]; !ok {
			missing = append(missing, required)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("required models missing from LiteLLM and overrides: %s", strings.Join(missing, ", "))
	}
	sum := sha256.Sum256(raw)
	file := cost.PriceFile{Source: source, SourceSHA256: hex.EncodeToString(sum[:])}
	for _, row := range rows {
		file.Rows = append(file.Rows, row)
	}
	sort.Slice(file.Rows, func(i, j int) bool { return file.Rows[i].Model < file.Rows[j].Model })
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(file); err != nil {
		return err
	}
	return os.WriteFile(out, buffer.Bytes(), 0o644)
}

func load(source string) ([]byte, error) {
	if !strings.HasPrefix(source, "http://") && !strings.HasPrefix(source, "https://") {
		return os.ReadFile(source)
	}
	client := &http.Client{Timeout: fetchTimeout}
	response, err := client.Get(source)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", source, response.Status)
	}
	return io.ReadAll(response.Body)
}

func readOverrides(path string) (overrides, error) {
	var extra overrides
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return extra, nil
	}
	if err != nil {
		return extra, err
	}
	if err := json.Unmarshal(raw, &extra); err != nil {
		return extra, fmt.Errorf("parse %s: %w", path, err)
	}
	return extra, nil
}

func fromLiteLLM(key string, entry litellmEntry) (cost.PriceRow, bool) {
	if strings.Contains(key, "/") || !pricedProviders[entry.Provider] || !pricedModes[entry.Mode] {
		return cost.PriceRow{}, false
	}
	if entry.Input == nil || entry.Output == nil || *entry.Input <= 0 || *entry.Output <= 0 {
		return cost.PriceRow{}, false
	}
	input := perMTok(*entry.Input)
	row := cost.PriceRow{
		Model:          key,
		Provider:       entry.Provider,
		Input:          input,
		Output:         perMTok(*entry.Output),
		CacheWrite5m:   input,
		CacheRead:      input,
		FastMultiplier: 1,
		SourceRef:      sourceRefStart + key,
	}
	if entry.CacheCreation != nil {
		row.CacheWrite5m = perMTok(*entry.CacheCreation)
	}
	row.CacheWrite1h = row.CacheWrite5m
	if entry.CacheCreationAbove1h != nil {
		row.CacheWrite1h = perMTok(*entry.CacheCreationAbove1h)
	}
	if entry.CacheRead != nil {
		row.CacheRead = perMTok(*entry.CacheRead)
	}
	switch {
	case entry.MaxInputTokens != nil:
		row.ContextWindow = int(*entry.MaxInputTokens)
	case entry.MaxTokens != nil:
		row.ContextWindow = int(*entry.MaxTokens)
	}
	return row, true
}

func perMTok(perToken float64) float64 {
	return math.Round(perToken*perMillion*1e6) / 1e6
}

func apply(row cost.PriceRow, override overrideRow) cost.PriceRow {
	row.Model = override.Model
	if override.Provider != "" {
		row.Provider = override.Provider
	}
	set := func(target *float64, value *float64) {
		if value != nil {
			*target = *value
		}
	}
	set(&row.Input, override.Input)
	set(&row.Output, override.Output)
	set(&row.CacheWrite5m, override.CacheWrite5m)
	set(&row.CacheWrite1h, override.CacheWrite1h)
	set(&row.CacheRead, override.CacheRead)
	set(&row.FastMultiplier, override.FastMultiplier)
	if override.ContextWindow != nil {
		row.ContextWindow = *override.ContextWindow
	}
	if row.FastMultiplier <= 0 {
		row.FastMultiplier = 1
	}
	if row.SourceRef == "" {
		row.SourceRef = override.SourceRef
	} else {
		row.SourceRef += "; " + override.SourceRef
	}
	return row
}
