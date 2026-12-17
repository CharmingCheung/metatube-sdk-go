package fusion

import (
	"time"

	"github.com/metatube-community/metatube-sdk-go/model"
)

const (
	ProviderStatusHit           = "hit"
	ProviderStatusMiss          = "miss"
	ProviderStatusError         = "error"
	ProviderStatusCooldown      = "cooldown"
	ProviderStatusSkippedRule   = "skipped_rule"
	ProviderStatusSkippedFormat = "skipped_format"
	ProviderStatusDisabled      = "disabled"
)

// ProviderTrace records the execution outcome of a single provider during a fusion scrape.
type ProviderTrace struct {
	Provider      string           `json:"provider"`
	Group         string           `json:"group"`
	Status        string           `json:"status"`
	Reason        string           `json:"reason,omitempty"`
	DurationMs    int64            `json:"duration_ms"`
	RetryAfter    *time.Time       `json:"retry_after,omitempty"`
	QueryUsed     string           `json:"query_used,omitempty"`
	MatchedID     string           `json:"matched_id,omitempty"`
	MatchedNumber string           `json:"matched_number,omitempty"`
	Info          *model.MovieInfo `json:"info,omitempty"`
}

// ImageProbeResult describes the health check outcome of a single candidate image URL.
type ImageProbeResult struct {
	Target     string `json:"target"` // "cover" or "thumb"
	Kind       string `json:"kind"`   // "big_cover", "cover", "big_thumb", "thumb"
	Provider   string `json:"provider"`
	URL        string `json:"url"`
	Status     string `json:"status"` // "ok", "http_error", "decode_error", "too_small", "placeholder"
	HTTPStatus int    `json:"http_status,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Bytes      int    `json:"bytes,omitempty"`
	Selected   bool   `json:"selected"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// Trace is the full diagnostic report of a fusion scrape run, used by the WebUI playground.
type Trace struct {
	Query              string                `json:"query"`
	RoutingKey         RoutingKey            `json:"routing_key"`
	MatchedRule        *RoutingRule          `json:"matched_rule,omitempty"`
	UsedColdStartProbe bool                  `json:"used_cold_start_probe"`
	UsedFallbackProbe  bool                  `json:"used_fallback_probe"`
	RuleAction         string                `json:"rule_action"` // "matched", "auto_created", "auto_updated", "cold_start_dry_run", "none"
	Providers          []ProviderTrace       `json:"providers"`
	Merged             *model.MovieInfo      `json:"merged,omitempty"`
	FieldTraces        map[string]FieldTrace `json:"field_traces,omitempty"`
	ImageProbes        []ImageProbeResult    `json:"image_probes,omitempty"`
	TotalDurationMs    int64                 `json:"total_duration_ms"`
}

// DebugRequest represents a playground scrape/test request from the WebUI.
type DebugRequest struct {
	Query          string  `json:"query" binding:"required"`
	SkipCache      bool    `json:"skip_cache"`
	ProbeImages    bool    `json:"probe_images"`
	ApplyAutoLearn bool    `json:"apply_auto_learn"`
	DraftConfig    *Config `json:"draft_config,omitempty"`
}

// ScheduledProvider summarizes a provider that is about to be queried.
type ScheduledProvider struct {
	Provider string `json:"provider"`
	Group    string `json:"group"`
}

// ProgressEvent is emitted incrementally during streaming debug runs (SSE).
type ProgressEvent struct {
	Type        string `json:"type"`
	ElapsedMs   int64  `json:"elapsed_ms"`
	Phase       string `json:"phase,omitempty"`
	Message     string `json:"message,omitempty"`
	Completed   int    `json:"completed,omitempty"`
	Total       int    `json:"total,omitempty"`

	// Optional typed payloads per event type:
	RoutingKey         *RoutingKey           `json:"routing_key,omitempty"`
	MatchedRule        *RoutingRule          `json:"matched_rule,omitempty"`
	UsedColdStartProbe bool                  `json:"used_cold_start_probe,omitempty"`
	RuleAction         string                `json:"rule_action,omitempty"`
	Scheduled          []ScheduledProvider   `json:"scheduled,omitempty"`
	Skipped            []ProviderTrace       `json:"skipped,omitempty"`
	Provider           *ProviderTrace        `json:"provider,omitempty"`
	Merged             *model.MovieInfo      `json:"merged,omitempty"`
	FieldTraces        map[string]FieldTrace `json:"field_traces,omitempty"`
	ImageProbe         *ImageProbeResult     `json:"image_probe,omitempty"`
	Trace              *Trace                `json:"trace,omitempty"`
}

// ProgressCallback receives streaming debug progress events.
type ProgressCallback func(ProgressEvent)
