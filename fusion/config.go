package fusion

import (
	"slices"
	"strings"
	"time"
)

const (
	ProviderName = "fusion"

	MatchTypePrefix = "prefix"
	MatchTypeRegex  = "regex"

	OriginPreset = "preset"
	OriginAuto   = "auto"
	OriginManual = "manual"

	ModeFirstNonEmpty = "first_non_empty"
	ModeMergeUnique   = "merge_unique"
	ModeLongest       = "longest"

	GroupOfficial  = "official"
	GroupCommunity = "community"
	GroupDisabled  = "disabled"

	GroupRefOfficial  = "group:official"
	GroupRefCommunity = "group:community"

	FormatFull  = "{full}"
	FormatShort = "{short}"
)

// Config represents the persisted fusion configuration (fusion.yaml).
type Config struct {
	Version             int                  `yaml:"version" json:"version"`
	Enabled             bool                 `yaml:"enabled" json:"enabled"`
	AutoUseFusion       bool                 `yaml:"auto_use_fusion" json:"auto_use_fusion"`
	AutoLearn           bool                 `yaml:"auto_learn" json:"auto_learn"`
	FallbackProbeOnMiss bool                 `yaml:"fallback_probe_on_miss" json:"fallback_probe_on_miss"`
	Groups              ProviderGroups       `yaml:"groups" json:"groups"`
	ProbePool           ProbePoolConfig      `yaml:"probe_pool" json:"probe_pool"`
	ImageFallback       ImageFallbackConfig  `yaml:"image_fallback" json:"image_fallback"`
	FieldPolicy         map[string]FieldRule `yaml:"field_policy" json:"field_policy"`
	Rules               []RoutingRule        `yaml:"rules" json:"rules"`
}

// ProviderGroups categorizes known providers into official, community, or globally disabled.
type ProviderGroups struct {
	Official  []string `yaml:"official" json:"official"`
	Community []string `yaml:"community" json:"community"`
	Disabled  []string `yaml:"disabled" json:"disabled"`
}

// ProbePoolConfig controls which providers are queried during cold-start prefix discovery.
type ProbePoolConfig struct {
	Official  []string `yaml:"official" json:"official"`
	Community []string `yaml:"community" json:"community"`
}

// ImageFallbackConfig controls image health validation and broken/placeholder fallback.
type ImageFallbackConfig struct {
	Enabled           bool `yaml:"enabled" json:"enabled"`
	MinWidth          int  `yaml:"min_width" json:"min_width"`
	MinHeight         int  `yaml:"min_height" json:"min_height"`
	MinBytes          int  `yaml:"min_bytes" json:"min_bytes"`
	DetectPlaceholder bool `yaml:"detect_placeholder" json:"detect_placeholder"`
}

// FieldRule defines per-field provider priority order and merge mode.
type FieldRule struct {
	Order []string `yaml:"order" json:"order"`
	Mode  string   `yaml:"mode" json:"mode"`
}

// RoutingRule maps a movie number prefix or regex pattern to specific official and community providers.
type RoutingRule struct {
	ID              string               `yaml:"id" json:"id"`
	Pattern         string               `yaml:"pattern" json:"pattern"`
	MatchType       string               `yaml:"match_type" json:"match_type"`
	Aliases         []string             `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	ProviderFormats map[string]string    `yaml:"provider_formats,omitempty" json:"provider_formats,omitempty"`
	Origin          string               `yaml:"origin" json:"origin"`
	Locked          bool                 `yaml:"locked" json:"locked"`
	Official        []string             `yaml:"official" json:"official"`
	Community       []string             `yaml:"community" json:"community"`
	FieldOverrides  map[string]FieldRule `yaml:"field_overrides,omitempty" json:"field_overrides,omitempty"`
	Note            string               `yaml:"note,omitempty" json:"note,omitempty"`
	HitCount        int                  `yaml:"hit_count,omitempty" json:"hit_count,omitempty"`
	SampleNumbers   []string             `yaml:"sample_numbers,omitempty" json:"sample_numbers,omitempty"`
	UpdatedAt       time.Time            `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
}

// DefaultConfig returns a balanced out-of-the-box fusion configuration.
func DefaultConfig() *Config {
	now := time.Now().UTC()
	return &Config{
		Version:             1,
		Enabled:             true,
		AutoUseFusion:       true,
		AutoLearn:           true,
		FallbackProbeOnMiss: true,
		Groups: ProviderGroups{
			Official: []string{
				"FANZA", "MGS", "SOD", "FALENO", "DAHLIA", "DUGA",
				"Getchu", "Gcolle", "Pcolle", "MyWife",
				"1Pondo", "Caribbeancom", "CaribbeancomPR", "10musume",
				"Pacopacomama", "Heyzo", "Heydouga", "Muramura",
				"Kin8tengoku", "TokyoHot", "C0930", "H0930", "H4610", "FC2",
			},
			Community: []string{
				"AVBASE", "JAVBus", "JAV321", "JAVFree",
				"AVEntertainments", "FC2PPVDB", "FC2Hub", "FC2DB",
			},
			Disabled: []string{},
		},
		ProbePool: ProbePoolConfig{
			Official: []string{
				"FANZA", "MGS", "SOD", "FALENO", "DAHLIA", "DUGA",
				"1Pondo", "Caribbeancom", "10musume", "Pacopacomama",
				"Heyzo", "MyWife", "FC2",
			},
			Community: []string{
				"AVBASE", "JAVBus", "JAV321", "FC2PPVDB", "FC2Hub", "FC2DB",
			},
		},
		ImageFallback: ImageFallbackConfig{
			Enabled:           true,
			MinWidth:          120,
			MinHeight:         120,
			MinBytes:          2048,
			DetectPlaceholder: true,
		},
		FieldPolicy: DefaultFieldPolicy(),
		Rules: []RoutingRule{
			{
				ID:        "preset-abw",
				Pattern:   "ABW",
				MatchType: MatchTypePrefix,
				Origin:    OriginPreset,
				Locked:    false,
				Official:  []string{"MGS", "FANZA"},
				Community: []string{"AVBASE", "JAVBus", "JAV321"},
				Note:      "Prestige (蚊香社) 系列：官方走 MGS/FANZA，演员校准走民间库",
				UpdatedAt: now,
			},
			{
				ID:        "preset-mgs-shirouto",
				Pattern:   `^(?:200GANA|259LUXU|300MIUM|300MAAN|300NTK|261ARA|SIRO|230ORE|390JAC|277DCV|326EVA|420HOI|435MFC|345SIMM|229SCUTE)`,
				MatchType: MatchTypeRegex,
				Aliases: []string{
					"LUXU=259LUXU",
					"GANA=200GANA",
					"MIUM=300MIUM",
					"MAAN=300MAAN",
					"NTK=300NTK",
					"ARA=261ARA",
					"ORE=230ORE",
					"DCV=277DCV",
					"JAC=390JAC",
					"EVA=326EVA",
					"HOI=420HOI",
					"MFC=435MFC",
					"SIMM=345SIMM",
					"SCUTE=229SCUTE",
				},
				ProviderFormats: map[string]string{
					"MGS":    FormatFull,
					"AVBASE": FormatFull,
					"JavBus": FormatShort,
				},
				Origin:    OriginPreset,
				Locked:    false,
				Official:  []string{"MGS", "FANZA"},
				Community: []string{"AVBASE", "JavBus", "JAV321"},
				Note:      "MGS 素人系列：MGS/AVBASE 用规范全称(259LUXU)，JavBus 用简写(LUXU)，演员校准走民间库",
				UpdatedAt: now,
			},
			{
				ID:        "preset-fc2",
				Pattern:   "FC2",
				MatchType: MatchTypePrefix,
				Origin:    OriginPreset,
				Locked:    false,
				Official:  []string{"FC2"},
				Community: []string{"FC2PPVDB", "FC2Hub", "FC2DB", "AVBASE"},
				Note:      "FC2 PPV 系列",
				UpdatedAt: now,
			},
			{
				ID:        "preset-uncensored-6-3",
				Pattern:   `^\d{6}[-_]\d{3}$`,
				MatchType: MatchTypeRegex,
				Origin:    OriginPreset,
				Locked:    false,
				Official:  []string{"1Pondo", "Caribbeancom", "10musume", "Pacopacomama", "Muramura"},
				Community: []string{"JAVBus", "AVBASE"},
				Note:      "6位-3位无码片商（一本道/加勒比/天然素人/帕克帕克等）",
				UpdatedAt: now,
			},
			{
				ID:        "preset-heyzo",
				Pattern:   "HEYZO",
				MatchType: MatchTypePrefix,
				Origin:    OriginPreset,
				Locked:    false,
				Official:  []string{"Heyzo"},
				Community: []string{"JAVBus", "AVBASE"},
				Note:      "Heyzo 无码系列",
				UpdatedAt: now,
			},
			{
				ID:        "preset-mywife",
				Pattern:   "MYWIFE",
				MatchType: MatchTypePrefix,
				Origin:    OriginPreset,
				Locked:    false,
				Official:  []string{"MyWife"},
				Community: []string{"AVBASE", "JAVBus"},
				Note:      "MyWife 官网系列",
				UpdatedAt: now,
			},
		},
	}
}

// DefaultFieldPolicy returns sensible default priorities:
// community providers first for actors (real stage names), official first for rich text & cover.
func DefaultFieldPolicy() map[string]FieldRule {
	return map[string]FieldRule{
		"actors": {
			Order: []string{"AVBASE", "JAVBus", "JAV321", GroupRefCommunity, GroupRefOfficial},
			Mode:  ModeFirstNonEmpty,
		},
		"summary": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"title": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"cover": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"thumb": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"preview_images": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"preview_video": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"director": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"maker": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"label": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"series": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"genres": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321"},
			Mode:  ModeMergeUnique,
		},
		"score": {
			Order: []string{"FANZA", "MGS", "AVBASE", "JAV321", GroupRefOfficial, GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"runtime": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
		"release_date": {
			Order: []string{"FANZA", "MGS", GroupRefOfficial, "AVBASE", "JAVBus", "JAV321", GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		},
	}
}

// Clone deep-copies Config for safe concurrent read/edit.
func (c *Config) Clone() *Config {
	if c == nil {
		return DefaultConfig()
	}
	cp := *c
	cp.Groups.Official = slices.Clone(c.Groups.Official)
	cp.Groups.Community = slices.Clone(c.Groups.Community)
	cp.Groups.Disabled = slices.Clone(c.Groups.Disabled)
	cp.ProbePool.Official = slices.Clone(c.ProbePool.Official)
	cp.ProbePool.Community = slices.Clone(c.ProbePool.Community)
	cp.FieldPolicy = make(map[string]FieldRule, len(c.FieldPolicy))
	for k, v := range c.FieldPolicy {
		cp.FieldPolicy[k] = FieldRule{
			Order: slices.Clone(v.Order),
			Mode:  v.Mode,
		}
	}
	cp.Rules = make([]RoutingRule, len(c.Rules))
	for i, r := range c.Rules {
		rCopy := r
		rCopy.Aliases = slices.Clone(r.Aliases)
		if len(r.ProviderFormats) > 0 {
			rCopy.ProviderFormats = make(map[string]string, len(r.ProviderFormats))
			for k, v := range r.ProviderFormats {
				rCopy.ProviderFormats[k] = v
			}
		}
		rCopy.Official = slices.Clone(r.Official)
		rCopy.Community = slices.Clone(r.Community)
		rCopy.SampleNumbers = slices.Clone(r.SampleNumbers)
		if len(r.FieldOverrides) > 0 {
			rCopy.FieldOverrides = make(map[string]FieldRule, len(r.FieldOverrides))
			for k, v := range r.FieldOverrides {
				rCopy.FieldOverrides[k] = FieldRule{
					Order: slices.Clone(v.Order),
					Mode:  v.Mode,
				}
			}
		}
		cp.Rules[i] = rCopy
	}
	return &cp
}

// Normalize fills missing defaults and deduplicates slices.
func (c *Config) Normalize() {
	if c.Version <= 0 {
		c.Version = 1
	}
	c.Groups.Official = dedupeNames(c.Groups.Official)
	c.Groups.Community = dedupeNames(c.Groups.Community)
	c.Groups.Disabled = dedupeNames(c.Groups.Disabled)
	c.ProbePool.Official = dedupeNames(c.ProbePool.Official)
	c.ProbePool.Community = dedupeNames(c.ProbePool.Community)

	defaults := DefaultFieldPolicy()
	if c.FieldPolicy == nil {
		c.FieldPolicy = defaults
	} else {
		for k, def := range defaults {
			if existing, ok := c.FieldPolicy[k]; !ok || len(existing.Order) == 0 {
				c.FieldPolicy[k] = def
			} else if existing.Mode == "" {
				existing.Mode = def.Mode
				c.FieldPolicy[k] = existing
			}
		}
	}

	if c.ImageFallback.MinWidth <= 0 {
		c.ImageFallback.MinWidth = 120
	}
	if c.ImageFallback.MinHeight <= 0 {
		c.ImageFallback.MinHeight = 120
	}
	if c.ImageFallback.MinBytes <= 0 {
		c.ImageFallback.MinBytes = 2048
	}

	for i := range c.Rules {
		r := &c.Rules[i]
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.MatchType == "" {
			r.MatchType = MatchTypePrefix
		}
		if r.MatchType == MatchTypePrefix {
			r.Pattern = strings.ToUpper(r.Pattern)
		}
		if r.Origin == "" {
			r.Origin = OriginManual
		}
		if r.ID == "" {
			r.ID = makeRuleID(r.MatchType, r.Pattern)
		}
		r.Aliases = normalizeUpperAliases(r.Aliases, r.Pattern)
		r.ProviderFormats = normalizeProviderFormats(r.ProviderFormats)
		r.Official = dedupeNames(r.Official)
		r.Community = dedupeNames(r.Community)
		r.SampleNumbers = dedupeStrings(r.SampleNumbers)
	}
}

// ProviderGroup returns official / community / disabled / other for a provider name (case-insensitive).
func (c *Config) ProviderGroup(name string) string {
	if containsFold(c.Groups.Disabled, name) {
		return GroupDisabled
	}
	if containsFold(c.Groups.Official, name) {
		return GroupOfficial
	}
	if containsFold(c.Groups.Community, name) {
		return GroupCommunity
	}
	return "other"
}

// IsDisabled reports whether a provider is globally disabled in fusion config.
func (c *Config) IsDisabled(name string) bool {
	return containsFold(c.Groups.Disabled, name)
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}

func dedupeNames(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		k := strings.ToLower(s)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, s)
	}
	return out
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func makeRuleID(matchType, pattern string) string {
	clean := strings.ToLower(strings.TrimSpace(pattern))
	var b strings.Builder
	b.WriteString(matchType)
	b.WriteByte('-')
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func normalizeUpperAliases(in []string, exclude string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	ex := strings.ToUpper(strings.TrimSpace(exclude))
	for _, s := range in {
		u := strings.ToUpper(strings.TrimSpace(s))
		if u == "" || u == ex {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeProviderFormats(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		pk := strings.TrimSpace(k)
		raw := strings.TrimSpace(v)
		if pk == "" || raw == "" {
			continue
		}
		lower := strings.ToLower(raw)
		if lower == FormatFull || lower == FormatShort {
			out[pk] = lower
		} else {
			out[pk] = strings.ToUpper(raw)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
