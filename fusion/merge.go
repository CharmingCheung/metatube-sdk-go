package fusion

import (
	"slices"
	"strings"

	"github.com/lib/pq"
	"gorm.io/datatypes"

	"github.com/metatube-community/metatube-sdk-go/model"
)

// FieldCandidate records what a single provider supplied for a specific field.
type FieldCandidate struct {
	Provider string `json:"provider"`
	Value    any    `json:"value"`
}

// FieldTrace captures the winning provider, final value, and all candidate values for a field.
type FieldTrace struct {
	Field      string           `json:"field"`
	Mode       string           `json:"mode"`
	Winner     string           `json:"winner"`
	Winners    []string         `json:"winners,omitempty"`
	Value      any              `json:"value"`
	Candidates []FieldCandidate `json:"candidates"`
}

// MergeResult contains the merged MovieInfo, provenance per field, image candidates, and source IDs.
type MergeResult struct {
	Movie           *model.MovieInfo
	FieldTraces     map[string]FieldTrace
	FieldSources    map[string]string
	CoverCandidates []model.FusionImageCandidate
	ThumbCandidates []model.FusionImageCandidate
	SourceIDs       map[string]string
}

// Merge combines multiple provider MovieInfo records into a single fused MovieInfo according to cfg and rule.
func Merge(canonicalNumber string, rule *RoutingRule, cfg *Config, sources map[string]*model.MovieInfo) *MergeResult {
	res := &MergeResult{
		FieldTraces:  make(map[string]FieldTrace),
		FieldSources: make(map[string]string),
		SourceIDs:    make(map[string]string, len(sources)),
	}
	if len(sources) == 0 {
		return res
	}

	// Build case-insensitive lookup for sources.
	byLower := make(map[string]*model.MovieInfo, len(sources))
	allNames := make([]string, 0, len(sources))
	for name, info := range sources {
		if info == nil {
			continue
		}
		byLower[strings.ToLower(name)] = info
		allNames = append(allNames, name)
		res.SourceIDs[name] = info.ID
	}
	slices.Sort(allNames)

	movie := &model.MovieInfo{
		ID:       canonicalNumber,
		Number:   canonicalNumber,
		Provider: ProviderName,
	}

	resolveOrder := func(field string) ([]string, string) {
		fRule := effectiveFieldRule(field, rule, cfg)
		expanded := expandProviderOrder(fRule.Order, rule, cfg, allNames)
		return expanded, fRule.Mode
	}

	pickString := func(field string, getter func(*model.MovieInfo) string) string {
		order, mode := resolveOrder(field)
		trace := FieldTrace{Field: field, Mode: mode}
		var bestVal, bestProv string
		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil {
				continue
			}
			val := strings.TrimSpace(getter(info))
			if val == "" {
				continue
			}
			trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: val})
			if bestVal == "" {
				bestVal = val
				bestProv = info.Provider
			} else if mode == ModeLongest && len([]rune(val)) > len([]rune(bestVal)) {
				bestVal = val
				bestProv = info.Provider
			}
		}
		trace.Winner = bestProv
		trace.Value = bestVal
		res.FieldTraces[field] = trace
		if bestProv != "" {
			res.FieldSources[field] = bestProv
		}
		return bestVal
	}

	pickStringSlice := func(field string, getter func(*model.MovieInfo) []string) pq.StringArray {
		order, mode := resolveOrder(field)
		trace := FieldTrace{Field: field, Mode: mode}
		var merged []string
		seen := make(map[string]struct{})
		var winners []string

		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil {
				continue
			}
			vals := dedupeStrings(getter(info))
			if len(vals) == 0 {
				continue
			}
			trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: vals})

			if mode == ModeMergeUnique {
				added := false
				for _, v := range vals {
					key := strings.ToLower(v)
					if _, ok := seen[key]; ok {
						continue
					}
					seen[key] = struct{}{}
					merged = append(merged, v)
					added = true
				}
				if added {
					winners = append(winners, info.Provider)
				}
			} else if len(merged) == 0 {
				merged = vals
				winners = []string{info.Provider}
			}
		}

		if len(winners) > 0 {
			trace.Winner = winners[0]
			trace.Winners = winners
			res.FieldSources[field] = strings.Join(winners, "+")
		}
		trace.Value = merged
		res.FieldTraces[field] = trace
		return pq.StringArray(merged)
	}

	// Text & metadata fields.
	movie.Title = pickString("title", func(m *model.MovieInfo) string { return m.Title })
	movie.Summary = pickString("summary", func(m *model.MovieInfo) string { return m.Summary })
	movie.Director = pickString("director", func(m *model.MovieInfo) string { return m.Director })
	movie.Maker = pickString("maker", func(m *model.MovieInfo) string { return m.Maker })
	movie.Label = pickString("label", func(m *model.MovieInfo) string { return m.Label })
	movie.Series = pickString("series", func(m *model.MovieInfo) string { return m.Series })
	movie.Actors = pickStringSlice("actors", func(m *model.MovieInfo) []string { return m.Actors })
	movie.Genres = pickStringSlice("genres", func(m *model.MovieInfo) []string { return m.Genres })
	movie.PreviewImages = pickStringSlice("preview_images", func(m *model.MovieInfo) []string { return m.PreviewImages })

	// Homepage: follow title winner or official-first.
	movie.Homepage = pickString("homepage", func(m *model.MovieInfo) string { return m.Homepage })

	// Preview videos: follow preview_video policy.
	movie.PreviewVideoURL = pickString("preview_video", func(m *model.MovieInfo) string { return m.PreviewVideoURL })
	movie.PreviewVideoHLSURL = pickString("preview_video_hls", func(m *model.MovieInfo) string { return m.PreviewVideoHLSURL })

	// Score.
	{
		order, mode := resolveOrder("score")
		trace := FieldTrace{Field: "score", Mode: mode}
		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil || info.Score <= 0 {
				continue
			}
			trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: info.Score})
			if movie.Score == 0 {
				movie.Score = info.Score
				trace.Winner = info.Provider
				res.FieldSources["score"] = info.Provider
			}
		}
		trace.Value = movie.Score
		res.FieldTraces["score"] = trace
	}

	// Runtime.
	{
		order, mode := resolveOrder("runtime")
		trace := FieldTrace{Field: "runtime", Mode: mode}
		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil || info.Runtime <= 0 {
				continue
			}
			trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: info.Runtime})
			if movie.Runtime == 0 {
				movie.Runtime = info.Runtime
				trace.Winner = info.Provider
				res.FieldSources["runtime"] = info.Provider
			}
		}
		trace.Value = movie.Runtime
		res.FieldTraces["runtime"] = trace
	}

	// ReleaseDate.
	{
		order, mode := resolveOrder("release_date")
		trace := FieldTrace{Field: "release_date", Mode: mode}
		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil || isZeroDate(info.ReleaseDate) {
				continue
			}
			dateStr := formatDate(info.ReleaseDate)
			trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: dateStr})
			if isZeroDate(movie.ReleaseDate) {
				movie.ReleaseDate = info.ReleaseDate
				trace.Winner = info.Provider
				trace.Value = dateStr
				res.FieldSources["release_date"] = info.Provider
			}
		}
		res.FieldTraces["release_date"] = trace
	}

	// Cover & BigCover candidates (ordered for health fallback).
	{
		order, mode := resolveOrder("cover")
		trace := FieldTrace{Field: "cover", Mode: mode}
		seenURL := make(map[string]struct{})
		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil {
				continue
			}
			// Prefer BigCoverURL over CoverURL for the same provider.
			for _, pair := range []struct {
				url  string
				kind string
			}{
				{strings.TrimSpace(info.BigCoverURL), "big_cover"},
				{strings.TrimSpace(info.CoverURL), "cover"},
			} {
				if pair.url == "" {
					continue
				}
				if _, dup := seenURL[pair.url]; dup {
					continue
				}
				seenURL[pair.url] = struct{}{}
				res.CoverCandidates = append(res.CoverCandidates, model.FusionImageCandidate{
					Provider: info.Provider,
					URL:      pair.url,
					Kind:     pair.kind,
				})
				trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: pair.url})
				if movie.CoverURL == "" {
					movie.CoverURL = pair.url
					if pair.kind == "big_cover" {
						movie.BigCoverURL = pair.url
					}
					trace.Winner = info.Provider
					trace.Value = pair.url
					res.FieldSources["cover"] = info.Provider
				} else if movie.BigCoverURL == "" && pair.kind == "big_cover" {
					movie.BigCoverURL = pair.url
				}
			}
		}
		res.FieldTraces["cover"] = trace
	}

	// Thumb & BigThumb candidates (ordered for health fallback, with cover as tail fallback).
	{
		order, mode := resolveOrder("thumb")
		trace := FieldTrace{Field: "thumb", Mode: mode}
		seenURL := make(map[string]struct{})
		for _, p := range order {
			info := byLower[strings.ToLower(p)]
			if info == nil {
				continue
			}
			for _, pair := range []struct {
				url  string
				kind string
			}{
				{strings.TrimSpace(info.BigThumbURL), "big_thumb"},
				{strings.TrimSpace(info.ThumbURL), "thumb"},
			} {
				if pair.url == "" {
					continue
				}
				if _, dup := seenURL[pair.url]; dup {
					continue
				}
				seenURL[pair.url] = struct{}{}
				res.ThumbCandidates = append(res.ThumbCandidates, model.FusionImageCandidate{
					Provider: info.Provider,
					URL:      pair.url,
					Kind:     pair.kind,
				})
				trace.Candidates = append(trace.Candidates, FieldCandidate{Provider: info.Provider, Value: pair.url})
				if movie.ThumbURL == "" {
					movie.ThumbURL = pair.url
					if pair.kind == "big_thumb" {
						movie.BigThumbURL = pair.url
					}
					trace.Winner = info.Provider
					trace.Value = pair.url
					res.FieldSources["thumb"] = info.Provider
				} else if movie.BigThumbURL == "" && pair.kind == "big_thumb" {
					movie.BigThumbURL = pair.url
				}
			}
		}
		// Append cover candidates at the end as thumb fallback (MetaTube crops cover to poster).
		for _, cc := range res.CoverCandidates {
			if _, dup := seenURL[cc.URL]; dup {
				continue
			}
			seenURL[cc.URL] = struct{}{}
			res.ThumbCandidates = append(res.ThumbCandidates, cc)
		}
		res.FieldTraces["thumb"] = trace
	}

	// Ensure Number is canonicalized (or fall back to first source's number if canonical empty).
	if movie.Number == "" {
		for _, p := range allNames {
			if info := byLower[strings.ToLower(p)]; info != nil && info.Number != "" {
				movie.Number = info.Number
				break
			}
		}
	}
	if movie.ID == "" {
		movie.ID = movie.Number
	}

	res.Movie = movie
	return res
}

func effectiveFieldRule(field string, rule *RoutingRule, cfg *Config) FieldRule {
	if rule != nil && len(rule.FieldOverrides) > 0 {
		if ov, ok := rule.FieldOverrides[field]; ok && len(ov.Order) > 0 {
			if ov.Mode == "" {
				ov.Mode = ModeFirstNonEmpty
			}
			return ov
		}
	}
	if cfg != nil && len(cfg.FieldPolicy) > 0 {
		if fr, ok := cfg.FieldPolicy[field]; ok && len(fr.Order) > 0 {
			if fr.Mode == "" {
				fr.Mode = ModeFirstNonEmpty
			}
			return fr
		}
	}
	// Fallback for derived fields like homepage/preview_video_hls.
	if field == "homepage" || field == "preview_video_hls" {
		return FieldRule{
			Order: []string{"FANZA", "MGS", GroupRefOfficial, GroupRefCommunity},
			Mode:  ModeFirstNonEmpty,
		}
	}
	return FieldRule{
		Order: []string{GroupRefOfficial, GroupRefCommunity},
		Mode:  ModeFirstNonEmpty,
	}
}

func expandProviderOrder(order []string, rule *RoutingRule, cfg *Config, available []string) []string {
	out := make([]string, 0, len(available))
	seen := make(map[string]struct{}, len(available))

	add := func(name string) {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, name)
	}

	for _, item := range order {
		switch strings.ToLower(strings.TrimSpace(item)) {
		case GroupRefOfficial:
			if rule != nil {
				for _, p := range rule.Official {
					add(p)
				}
			}
			if cfg != nil {
				for _, p := range cfg.Groups.Official {
					add(p)
				}
			}
		case GroupRefCommunity:
			if rule != nil {
				for _, p := range rule.Community {
					add(p)
				}
			}
			if cfg != nil {
				for _, p := range cfg.Groups.Community {
					add(p)
				}
			}
		default:
			add(item)
		}
	}

	// Always append any remaining available providers as ultimate fallback.
	for _, p := range available {
		add(p)
	}
	return out
}

func isZeroDate(d datatypes.Date) bool {
	return d == (datatypes.Date{})
}

func formatDate(d datatypes.Date) string {
	b, err := d.MarshalJSON()
	if err != nil {
		return ""
	}
	return strings.Trim(string(b), `"`)
}
