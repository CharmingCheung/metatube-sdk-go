package engine

import (
	goerr "errors"
	"fmt"
	pkgurl "net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm/clause"

	"github.com/metatube-community/metatube-sdk-go/common/comparer"
	"github.com/metatube-community/metatube-sdk-go/common/number"
	mterrors "github.com/metatube-community/metatube-sdk-go/errors"
	"github.com/metatube-community/metatube-sdk-go/fusion"
	"github.com/metatube-community/metatube-sdk-go/model"
	mt "github.com/metatube-community/metatube-sdk-go/provider"
)

// ProviderMeta describes a registered movie provider for the fusion WebUI/API.
type ProviderMeta struct {
	Name           string  `json:"name"`
	URL            string  `json:"url"`
	Priority       float64 `json:"priority"`
	Group          string  `json:"group"`
	SupportsSearch bool    `json:"supports_search"`
	SupportsReview bool    `json:"supports_review"`
}

// FusionStore exposes the engine's fusion configuration store.
func (e *Engine) FusionStore() *fusion.Store {
	return e.fusionStore
}

// IsFusionEnabled reports whether the fusion aggregator is enabled.
func (e *Engine) IsFusionEnabled() bool {
	return e.fusionStore != nil && e.fusionStore.Get().Enabled
}

// IsAutoFusionEnabled reports whether Auto movie search should route through fusion.
func (e *Engine) IsAutoFusionEnabled() bool {
	if e.fusionStore == nil {
		return false
	}
	cfg := e.fusionStore.Get()
	return cfg.Enabled && cfg.AutoUseFusion
}

// IsFusionProviderName reports whether name refers to the virtual fusion provider.
func IsFusionProviderName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), fusion.ProviderName)
}

// IsMovieProviderOrFusion returns true for registered movie providers and the fusion virtual provider.
func (e *Engine) IsMovieProviderOrFusion(name string) bool {
	if IsFusionProviderName(name) {
		return e.IsFusionEnabled()
	}
	return e.IsMovieProvider(name)
}

// ListMovieProviderMetas returns sorted metadata for all registered movie providers.
func (e *Engine) ListMovieProviderMetas() []ProviderMeta {
	cfg := e.fusionStore.Get()
	out := make([]ProviderMeta, 0, e.movieProviders.Len())
	for _, p := range e.movieProviders.Iterator() {
		_, supportsSearch := p.(mt.MovieSearcher)
		_, supportsReview := p.(mt.MovieReviewer)
		out = append(out, ProviderMeta{
			Name:           p.Name(),
			URL:            p.URL().String(),
			Priority:       p.Priority(),
			Group:          cfg.ProviderGroup(p.Name()),
			SupportsSearch: supportsSearch,
			SupportsReview: supportsReview,
		})
	}
	slices.SortFunc(out, func(a, b ProviderMeta) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

type fusionRunOptions struct {
	SkipCache      bool
	ProbeImages    bool
	ApplyAutoLearn bool
	SaveDB         bool
	OnProgress     fusion.ProgressCallback
}

// SearchMovieFusion runs fusion aggregation for a movie query and returns fused search result(s).
func (e *Engine) SearchMovieFusion(keyword string, fallback bool) ([]*model.MovieSearchResult, error) {
	if !e.IsFusionEnabled() {
		return nil, mt.ErrProviderNotFound
	}
	cfg := e.fusionStore.Get()

	trace, cooldown, err := e.runFusion(keyword, cfg, fusionRunOptions{
		SkipCache:      false,
		ProbeImages:    false,
		ApplyAutoLearn: cfg.AutoLearn,
		SaveDB:         true,
	})
	if err != nil {
		return nil, err
	}
	if trace.Merged != nil && trace.Merged.IsValid() {
		return []*model.MovieSearchResult{trace.Merged.ToSearchResult()}, nil
	}

	// Fallback to existing fusion DB record if live sources missed.
	if fallback && trace.RoutingKey.CanonicalNumber != "" {
		if info, dbErr := e.getFusionMovieInfoFromDB(trace.RoutingKey.CanonicalNumber); dbErr == nil && info.IsValid() {
			return []*model.MovieSearchResult{info.ToSearchResult()}, nil
		}
	}

	if cooldown != nil {
		return nil, cooldown
	}
	return nil, mt.ErrInfoNotFound
}

// GetFusionMovieInfo returns fused movie metadata for id (canonical movie number).
func (e *Engine) GetFusionMovieInfo(id string, lazy bool) (*model.MovieInfo, error) {
	if !e.IsFusionEnabled() {
		return nil, mt.ErrProviderNotFound
	}
	cfg := e.fusionStore.Get()
	rk, _, _ := fusion.ResolveRouting(cfg, fusion.ExtractRoutingKey(id))
	canonical := rk.CanonicalNumber
	if canonical == "" {
		return nil, mt.ErrInvalidID
	}

	if lazy {
		if info, err := e.getFusionMovieInfoFromDB(canonical); err == nil && info.IsValid() {
			return info, nil
		}
	}

	trace, cooldown, err := e.runFusion(id, cfg, fusionRunOptions{
		SkipCache:      !lazy,
		ProbeImages:    false,
		ApplyAutoLearn: cfg.AutoLearn,
		SaveDB:         true,
	})
	if err != nil {
		return nil, err
	}
	if trace.Merged != nil && trace.Merged.IsValid() {
		return trace.Merged, nil
	}
	if cooldown != nil {
		return nil, cooldown
	}
	return nil, mt.ErrInfoNotFound
}

// DebugFusion executes a full fusion scrape and returns the complete diagnostic trace.
func (e *Engine) DebugFusion(req *fusion.DebugRequest) (*fusion.Trace, error) {
	return e.DebugFusionStream(req, nil)
}

// DebugFusionStream executes a fusion scrape and streams incremental ProgressEvents via onProgress.
func (e *Engine) DebugFusionStream(req *fusion.DebugRequest, onProgress fusion.ProgressCallback) (*fusion.Trace, error) {
	if req == nil || strings.TrimSpace(req.Query) == "" {
		return nil, mt.ErrInvalidKeyword
	}
	cfg := e.fusionStore.Get()
	isDraft := false
	if req.DraftConfig != nil {
		cfg = req.DraftConfig.Clone()
		cfg.Normalize()
		if err := fusion.ValidateConfig(cfg); err != nil {
			return nil, err
		}
		isDraft = true
	}

	trace, _, err := e.runFusion(req.Query, cfg, fusionRunOptions{
		SkipCache:      req.SkipCache,
		ProbeImages:    req.ProbeImages,
		ApplyAutoLearn: req.ApplyAutoLearn && !isDraft,
		SaveDB:         !isDraft,
		OnProgress:     onProgress,
	})
	return trace, err
}

func (e *Engine) runFusion(rawQuery string, cfg *fusion.Config, opts fusionRunOptions) (*fusion.Trace, mterrors.Retryable, error) {
	started := time.Now()
	query := strings.TrimSpace(rawQuery)
	if query == "" {
		return nil, nil, mt.ErrInvalidKeyword
	}

	trace := &fusion.Trace{
		Query:      query,
		RuleAction: "none",
	}

	emit := func(ev fusion.ProgressEvent) {
		if opts.OnProgress == nil {
			return
		}
		ev.ElapsedMs = time.Since(started).Milliseconds()
		opts.OnProgress(ev)
	}
	emit(fusion.ProgressEvent{
		Type:    "start",
		Phase:   "routing",
		Message: fmt.Sprintf("开始解析输入：%s", query),
	})

	// If query is a provider URL, fetch it first to derive the canonical movie number and seed hitSources.
	hitSources := make(map[string]*model.MovieInfo)
	var preTraces []fusion.ProviderTrace
	searchQuery := query
	if u, err := pkgurl.ParseRequestURI(query); err == nil && u.Scheme != "" && u.Host != "" {
		if urlProv, pErr := e.GetMovieProviderByURL(query); pErr == nil {
			t0 := time.Now()
			info, iErr := e.getMovieInfoByProviderURL(urlProv, query, !opts.SkipCache)
			pt := fusion.ProviderTrace{
				Provider:   urlProv.Name(),
				Group:      cfg.ProviderGroup(urlProv.Name()),
				DurationMs: time.Since(t0).Milliseconds(),
			}
			if iErr == nil && info != nil && info.IsValid() {
				pt.Status = fusion.ProviderStatusHit
				pt.MatchedID = info.ID
				pt.MatchedNumber = info.Number
				pt.Info = info
				hitSources[urlProv.Name()] = info
				if info.Number != "" {
					searchQuery = info.Number
				}
			} else {
				pt.Status = fusion.ProviderStatusError
				if iErr != nil {
					pt.Reason = iErr.Error()
				}
			}
			preTraces = append(preTraces, pt)
		}
	}

	rk, matchedRule, hasRule := fusion.ResolveRouting(cfg, fusion.ExtractRoutingKey(searchQuery))
	trace.RoutingKey = rk
	if rk.CanonicalNumber == "" {
		trace.TotalDurationMs = time.Since(started).Milliseconds()
		return trace, nil, mt.ErrInvalidKeyword
	}

	if hasRule {
		trace.MatchedRule = matchedRule
		trace.RuleAction = "matched"
	} else {
		trace.UsedColdStartProbe = true
	}

	allProviders := e.sortedMovieProviders()
	alreadyDone := make(map[string]struct{}, len(preTraces))
	for _, pt := range preTraces {
		alreadyDone[strings.ToLower(pt.Provider)] = struct{}{}
	}

	var scheduled []mt.MovieProvider
	var skippedTraces []fusion.ProviderTrace

	if hasRule {
		allowed := buildNameSet(matchedRule.Official, matchedRule.Community)
		for _, p := range allProviders {
			if _, ok := alreadyDone[strings.ToLower(p.Name())]; ok {
				continue
			}
			if cfg.IsDisabled(p.Name()) {
				skippedTraces = append(skippedTraces, fusion.ProviderTrace{
					Provider: p.Name(),
					Group:    fusion.GroupDisabled,
					Status:   fusion.ProviderStatusDisabled,
					Reason:   "已在全局策略中禁用",
				})
				continue
			}
			if _, ok := allowed[strings.ToLower(p.Name())]; ok {
				scheduled = append(scheduled, p)
			} else {
				skippedTraces = append(skippedTraces, fusion.ProviderTrace{
					Provider: p.Name(),
					Group:    cfg.ProviderGroup(p.Name()),
					Status:   fusion.ProviderStatusSkippedRule,
					Reason:   fmt.Sprintf("未在命中规则 %q 的信源列表中", matchedRule.Pattern),
				})
			}
		}
	} else {
		// Cold-start discovery: filter by probe pool + provider local keyword/ID normalization.
		pool := buildNameSet(cfg.ProbePool.Official, cfg.ProbePool.Community)
		usePool := len(pool) > 0
		for _, p := range allProviders {
			if _, ok := alreadyDone[strings.ToLower(p.Name())]; ok {
				continue
			}
			if cfg.IsDisabled(p.Name()) {
				skippedTraces = append(skippedTraces, fusion.ProviderTrace{
					Provider: p.Name(),
					Group:    fusion.GroupDisabled,
					Status:   fusion.ProviderStatusDisabled,
					Reason:   "已在全局策略中禁用",
				})
				continue
			}
			if usePool {
				if _, ok := pool[strings.ToLower(p.Name())]; !ok {
					skippedTraces = append(skippedTraces, fusion.ProviderTrace{
						Provider: p.Name(),
						Group:    cfg.ProviderGroup(p.Name()),
						Status:   fusion.ProviderStatusSkippedRule,
						Reason:   "不在冷启动探测池中",
					})
					continue
				}
			}
			if !providerAcceptsAnyVariant(p, rk.Variants) {
				skippedTraces = append(skippedTraces, fusion.ProviderTrace{
					Provider: p.Name(),
					Group:    cfg.ProviderGroup(p.Name()),
					Status:   fusion.ProviderStatusSkippedFormat,
					Reason:   "番号格式不匹配该平台规则，已本地过滤",
				})
				continue
			}
			scheduled = append(scheduled, p)
		}
	}

	// Notify UI immediately of routing match, scheduled providers, and skipped providers.
	schedList := make([]fusion.ScheduledProvider, 0, len(scheduled))
	for _, p := range scheduled {
		schedList = append(schedList, fusion.ScheduledProvider{
			Provider: p.Name(),
			Group:    cfg.ProviderGroup(p.Name()),
		})
	}
	routingMsg := fmt.Sprintf("冷启动探测：过滤掉 %d 个无关平台，并发查询 %d 个候选平台", len(skippedTraces), len(schedList))
	if hasRule {
		routingMsg = fmt.Sprintf("命中规则 %q：并发查询 %d 个指定平台，跳过 %d 个无关平台", matchedRule.Pattern, len(schedList), len(skippedTraces))
	}
	rkCopy := rk
	emit(fusion.ProgressEvent{
		Type:               "routing",
		Phase:              "fetching",
		Message:            routingMsg,
		RoutingKey:         &rkCopy,
		MatchedRule:        matchedRule,
		UsedColdStartProbe: trace.UsedColdStartProbe,
		Scheduled:          schedList,
		Skipped:            skippedTraces,
		Completed:          0,
		Total:              len(schedList),
	})

	// Execute scheduled providers concurrently.
	runTraces, cooldown := e.executeFusionProviders(scheduled, rk, matchedRule, cfg, opts.SkipCache, func(pt fusion.ProviderTrace, done, total int) {
		ptCopy := pt
		emit(fusion.ProgressEvent{
			Type:      "provider_done",
			Phase:     "fetching",
			Provider:  &ptCopy,
			Completed: done,
			Total:     total,
		})
	})
	for _, pt := range runTraces {
		if pt.Status == fusion.ProviderStatusHit && pt.Info != nil {
			hitSources[pt.Provider] = pt.Info
		}
	}

	// If a matched rule returned 0 hits and fallback probing is enabled, try remaining probe pool providers.
	if hasRule && len(hitSources) == 0 && cfg.FallbackProbeOnMiss {
		pool := buildNameSet(cfg.ProbePool.Official, cfg.ProbePool.Community)
		usePool := len(pool) > 0
		queried := make(map[string]struct{}, len(scheduled)+len(preTraces))
		for _, p := range scheduled {
			queried[strings.ToLower(p.Name())] = struct{}{}
		}
		for k := range alreadyDone {
			queried[k] = struct{}{}
		}

		var fallbackScheduled []mt.MovieProvider
		newSkipped := make([]fusion.ProviderTrace, 0, len(skippedTraces))
		for _, st := range skippedTraces {
			if st.Status != fusion.ProviderStatusSkippedRule {
				newSkipped = append(newSkipped, st)
				continue
			}
			if usePool {
				if _, ok := pool[strings.ToLower(st.Provider)]; !ok {
					newSkipped = append(newSkipped, st)
					continue
				}
			}
			p, err := e.GetMovieProviderByName(st.Provider)
			if err != nil {
				newSkipped = append(newSkipped, st)
				continue
			}
			if _, done := queried[strings.ToLower(p.Name())]; done {
				continue
			}
			if !providerAcceptsAnyVariant(p, rk.Variants) {
				st.Status = fusion.ProviderStatusSkippedFormat
				st.Reason = "规则未命中后兜底探测：番号格式不匹配，已本地过滤"
				newSkipped = append(newSkipped, st)
				continue
			}
			fallbackScheduled = append(fallbackScheduled, p)
		}

		if len(fallbackScheduled) > 0 {
			trace.UsedFallbackProbe = true
			skippedTraces = newSkipped
			fbSched := make([]fusion.ScheduledProvider, 0, len(fallbackScheduled))
			for _, p := range fallbackScheduled {
				fbSched = append(fbSched, fusion.ScheduledProvider{
					Provider: p.Name(),
					Group:    cfg.ProviderGroup(p.Name()),
				})
			}
			emit(fusion.ProgressEvent{
				Type:      "fallback_start",
				Phase:     "fallback",
				Message:   fmt.Sprintf("命中规则内平台无结果，启动兜底探测（追加 %d 个平台）", len(fbSched)),
				Scheduled: fbSched,
				Completed: 0,
				Total:     len(fbSched),
			})
			fbTraces, fbCooldown := e.executeFusionProviders(fallbackScheduled, rk, matchedRule, cfg, opts.SkipCache, func(pt fusion.ProviderTrace, done, total int) {
				ptCopy := pt
				emit(fusion.ProgressEvent{
					Type:      "provider_done",
					Phase:     "fallback",
					Provider:  &ptCopy,
					Completed: done,
					Total:     total,
				})
			})
			runTraces = append(runTraces, fbTraces...)
			if cooldown == nil {
				cooldown = fbCooldown
			}
			for _, pt := range fbTraces {
				if pt.Status == fusion.ProviderStatusHit && pt.Info != nil {
					hitSources[pt.Provider] = pt.Info
				}
			}
		}
	}

	// Combine all provider traces in clean status order (hits first, then cooldown/miss/error, then skipped).
	allTraces := make([]fusion.ProviderTrace, 0, len(preTraces)+len(runTraces)+len(skippedTraces))
	allTraces = append(allTraces, preTraces...)
	allTraces = append(allTraces, runTraces...)
	allTraces = append(allTraces, skippedTraces...)
	sortProviderTraces(allTraces)
	trace.Providers = allTraces

	// Silent auto-learning when new prefix discovered or fallback probe discovered hits.
	if len(hitSources) > 0 {
		// If input was a short prefix (e.g. ABCD-123) and a hit returned a fuller numeric-prefixed canonical number (e.g. 555ABCD-123),
		// automatically upgrade canonical number and record the short prefix as an alias.
		rk = maybeUpgradeCanonicalFromHits(rk, hitSources)
		trace.RoutingKey = rk

		hitOfficial, hitCommunity := classifyHits(hitSources, cfg)
		learnedAliases, learnedFormats := extractLearnedAliasesAndFormats(rk, allTraces)

		if (trace.UsedColdStartProbe || trace.UsedFallbackProbe) && rk.Key != "" {
			if opts.ApplyAutoLearn && cfg.AutoLearn && e.fusionStore != nil {
				if action, learned, lErr := e.fusionStore.LearnRule(
					rk.Key, rk.MatchType, rk.CanonicalNumber, hitOfficial, hitCommunity, learnedAliases, learnedFormats,
				); lErr != nil {
					e.logger.Printf("Fusion auto-learn error for %s: %v", rk.Key, lErr)
				} else if action != "" {
					trace.RuleAction = action
					trace.MatchedRule = learned
					matchedRule = learned
				}
			} else if trace.UsedColdStartProbe {
				trace.RuleAction = "cold_start_dry_run"
			}
		} else if hasRule && opts.ApplyAutoLearn && e.fusionStore != nil && !opts.SkipCache {
			// Lightly track hit stats only when a rule matched and we're persisting.
			e.fusionStore.RecordHit(matchedRule.ID, rk.CanonicalNumber)
		}

		// Merge all hit MovieInfo records according to field policy.
		merged := fusion.Merge(rk.CanonicalNumber, matchedRule, cfg, hitSources)
		trace.Merged = merged.Movie
		trace.FieldTraces = merged.FieldTraces
		emit(fusion.ProgressEvent{
			Type:        "merged",
			Phase:       "probing_images",
			Message:     fmt.Sprintf("字段融合完成（共整合 %d 个命中平台）", len(hitSources)),
			Merged:      merged.Movie,
			FieldTraces: merged.FieldTraces,
			RuleAction:  trace.RuleAction,
			MatchedRule: trace.MatchedRule,
		})

		var workingCoverURL, workingCoverProvider string
		var workingThumbURL, workingThumbProvider string

		if opts.ProbeImages && merged.Movie != nil {
			totalProbes := min(len(merged.CoverCandidates), 5) + min(len(merged.ThumbCandidates), 5)
			probeDone := 0
			onProbe := func(pr fusion.ImageProbeResult) {
				probeDone++
				prCopy := pr
				emit(fusion.ProgressEvent{
					Type:       "image_probe",
					Phase:      "probing_images",
					ImageProbe: &prCopy,
					Completed:  probeDone,
					Total:      totalProbes,
				})
			}
			coverProbes, selCover := e.probeImageCandidates("cover", merged.CoverCandidates, cfg.ImageFallback, onProbe)
			trace.ImageProbes = append(trace.ImageProbes, coverProbes...)
			if selCover != nil {
				workingCoverURL = selCover.URL
				workingCoverProvider = selCover.Provider
				merged.Movie.CoverURL = selCover.URL
				if selCover.Kind == "big_cover" {
					merged.Movie.BigCoverURL = selCover.URL
				}
			}

			// Probe thumb candidates that differ from cover candidates.
			thumbProbes, selThumb := e.probeImageCandidates("thumb", merged.ThumbCandidates, cfg.ImageFallback, onProbe)
			trace.ImageProbes = append(trace.ImageProbes, thumbProbes...)
			if selThumb != nil {
				workingThumbURL = selThumb.URL
				workingThumbProvider = selThumb.Provider
				merged.Movie.ThumbURL = selThumb.URL
				if selThumb.Kind == "big_thumb" {
					merged.Movie.BigThumbURL = selThumb.URL
				}
			}
		}

		if opts.SaveDB && merged.Movie != nil && merged.Movie.IsValid() {
			rulePattern := ""
			if matchedRule != nil {
				rulePattern = matchedRule.Pattern
			}
			e.saveFusionResultToDB(merged, rulePattern, workingCoverURL, workingCoverProvider, workingThumbURL, workingThumbProvider)
		}
	}

	trace.TotalDurationMs = time.Since(started).Milliseconds()
	emit(fusion.ProgressEvent{
		Type:    "complete",
		Phase:   "done",
		Message: fmt.Sprintf("调试全部完成，耗时 %d ms", trace.TotalDurationMs),
		Trace:   trace,
	})
	return trace, cooldown, nil
}

func (e *Engine) executeFusionProviders(
	providers []mt.MovieProvider,
	rk fusion.RoutingKey,
	rule *fusion.RoutingRule,
	cfg *fusion.Config,
	skipCache bool,
	onEach func(pt fusion.ProviderTrace, done, total int),
) ([]fusion.ProviderTrace, mterrors.Retryable) {
	if len(providers) == 0 {
		return nil, nil
	}

	type result struct {
		trace    fusion.ProviderTrace
		cooldown mterrors.Retryable
	}
	ch := make(chan result, len(providers))
	var wg sync.WaitGroup

	for _, p := range providers {
		wg.Add(1)
		go func(provider mt.MovieProvider) {
			defer wg.Done()
			t0 := time.Now()
			queries := fusion.BuildProviderQueries(provider.Name(), rk, rule)
			info, matchedID, queryUsed, err := e.fetchSingleProviderForFusion(provider, queries, rk.Variants, !skipCache)
			pt := fusion.ProviderTrace{
				Provider:   provider.Name(),
				Group:      cfg.ProviderGroup(provider.Name()),
				DurationMs: time.Since(t0).Milliseconds(),
				QueryUsed:  queryUsed,
			}

			var cd mterrors.Retryable
			switch {
			case err == nil && info != nil && info.IsValid():
				pt.Status = fusion.ProviderStatusHit
				pt.MatchedID = info.ID
				pt.MatchedNumber = info.Number
				pt.Info = info
			case err != nil:
				var retry mterrors.Retryable
				if goerr.As(err, &retry) && retry.RetryAfter().After(time.Now()) {
					until := retry.RetryAfter().UTC()
					pt.Status = fusion.ProviderStatusCooldown
					pt.RetryAfter = &until
					pt.Reason = fmt.Sprintf("来源冷却中，建议重试时间 %s", until.Format(time.RFC3339))
					cd = retry
				} else if isNotFoundError(err) {
					pt.Status = fusion.ProviderStatusMiss
					pt.Reason = err.Error()
				} else {
					pt.Status = fusion.ProviderStatusError
					pt.Reason = err.Error()
				}
				pt.MatchedID = matchedID
			default:
				pt.Status = fusion.ProviderStatusMiss
				pt.Reason = "未找到匹配影片"
			}
			ch <- result{trace: pt, cooldown: cd}
		}(p)
	}

	go func() {
		wg.Wait()
		close(ch)
	}()

	traces := make([]fusion.ProviderTrace, 0, len(providers))
	var earliestCooldown mterrors.Retryable
	done := 0
	for r := range ch {
		done++
		traces = append(traces, r.trace)
		if r.cooldown != nil && (earliestCooldown == nil || r.cooldown.RetryAfter().Before(earliestCooldown.RetryAfter())) {
			earliestCooldown = r.cooldown
		}
		if onEach != nil {
			onEach(r.trace, done, len(providers))
		}
	}
	return traces, earliestCooldown
}

func (e *Engine) fetchSingleProviderForFusion(
	provider mt.MovieProvider,
	queries []string,
	variants []string,
	lazy bool,
) (*model.MovieInfo, string, string, error) {
	if len(queries) == 0 {
		return nil, "", "", mt.ErrInvalidKeyword
	}
	matchPool := append([]string{}, variants...)
	matchPool = append(matchPool, queries...)

	var lastID, lastQuery string
	var lastErr error

	for _, q := range queries {
		lastQuery = q
		info, matchedID, err := e.fetchSingleQueryForFusion(provider, q, matchPool, lazy)
		if err == nil && info != nil && info.IsValid() {
			return info, matchedID, q, nil
		}
		lastID = matchedID
		lastErr = err
		// Do not hammer a provider with secondary variants when cooling down or on hard non-404 errors.
		var retry mterrors.Retryable
		if goerr.As(err, &retry) && retry.RetryAfter().After(time.Now()) {
			return nil, lastID, q, err
		}
		if err != nil && !isNotFoundError(err) {
			return nil, lastID, q, err
		}
	}
	return nil, lastID, lastQuery, lastErr
}

func (e *Engine) fetchSingleQueryForFusion(
	provider mt.MovieProvider,
	query string,
	variants []string,
	lazy bool,
) (*model.MovieInfo, string, error) {
	if searcher, ok := provider.(mt.MovieSearcher); ok {
		kw := searcher.NormalizeMovieKeyword(query)
		if kw == "" {
			return nil, "", mt.ErrInvalidKeyword
		}
		// Check DB first when lazy is true to avoid redundant network searches.
		if lazy {
			if dbInfos, err := e.searchMovieFromDB(query, provider, false); err == nil && len(dbInfos) > 0 {
				if best := pickBestSearchMatch(variants, dbInfos); best != nil {
					if info, iErr := e.getMovieInfoByProviderID(provider, best.ID, true); iErr == nil && info.IsValid() {
						return info, best.ID, nil
					}
				}
			}
		}

		results, err := searcher.SearchMovie(kw)
		if err != nil {
			return nil, "", err
		}
		best := pickBestSearchMatch(variants, results)
		if best == nil {
			return nil, "", mt.ErrInfoNotFound
		}
		info, err := e.getMovieInfoByProviderID(provider, best.ID, lazy)
		return info, best.ID, err
	}

	// Direct ID lookup provider (e.g. 1Pondo, Caribbeancom, Heyzo, MyWife).
	id := provider.NormalizeMovieID(query)
	if id == "" {
		return nil, "", mt.ErrInvalidID
	}
	info, err := e.getMovieInfoByProviderID(provider, id, lazy)
	if err != nil {
		return nil, id, err
	}
	if !numbersMatchAny(info.Number, variants) {
		return nil, id, mt.ErrInfoNotFound
	}
	return info, info.ID, nil
}

func pickBestSearchMatch(variants []string, results []*model.MovieSearchResult) *model.MovieSearchResult {
	var best *model.MovieSearchResult
	bestScore := 0.0
	for _, r := range results {
		if r == nil || !r.IsValid() {
			continue
		}
		score := 0.0
		for _, v := range variants {
			if s := comparer.Compare(v, r.Number); s > score {
				score = s
			}
		}
		if numbersMatchAny(r.Number, variants) {
			score += 1.0
		} else if numbersMatchStrippedNumericPrefix(r.Number, variants) {
			score += 0.9
		}
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	// Require strong match to prevent fusing unrelated movies from fuzzy search engines.
	if best == nil || bestScore < 0.85 {
		return nil
	}
	return best
}

func numbersMatchAny(candidate string, variants []string) bool {
	nc := normalizeCompactNumber(candidate)
	if nc == "" {
		return false
	}
	for _, v := range variants {
		if nv := normalizeCompactNumber(v); nv != "" && nv == nc {
			return true
		}
	}
	return false
}

func numbersMatchStrippedNumericPrefix(candidate string, variants []string) bool {
	sc := stripLeadingDigitsCompact(candidate)
	if sc == "" {
		return false
	}
	for _, v := range variants {
		if sv := stripLeadingDigitsCompact(v); sv != "" && sv == sc {
			return true
		}
	}
	return false
}

// stripLeadingDigitsCompact converts "259LUXU-1843" or "LUXU-1843" -> "LUXU1843" (only when letter+digit structure exists).
func stripLeadingDigitsCompact(s string) string {
	rk := fusion.ExtractRoutingKey(s)
	if rk.MatchType != fusion.MatchTypePrefix || rk.Key == "" || rk.Suffix == "" {
		return ""
	}
	prefix := rk.Key
	if short, ok := fusion.StripNumericPrefix(prefix); ok {
		prefix = short
	}
	return strings.ToUpper(prefix + rk.Suffix)
}

func maybeUpgradeCanonicalFromHits(rk fusion.RoutingKey, hitSources map[string]*model.MovieInfo) fusion.RoutingKey {
	if rk.MatchType != fusion.MatchTypePrefix || rk.Key == "" || rk.Suffix == "" {
		return rk
	}
	// Already has a numeric prefix (e.g. 259LUXU) — keep canonical as-is.
	if _, hasNum := fusion.StripNumericPrefix(rk.Key); hasNum {
		return rk
	}
	for _, info := range hitSources {
		if info == nil || info.Number == "" {
			continue
		}
		hitRK := fusion.ExtractRoutingKey(info.Number)
		if hitRK.MatchType != fusion.MatchTypePrefix || hitRK.Key == "" || hitRK.Suffix == "" {
			continue
		}
		if short, hasNum := fusion.StripNumericPrefix(hitRK.Key); hasNum &&
			strings.EqualFold(short, rk.Key) &&
			strings.EqualFold(hitRK.Suffix, rk.Suffix) {
			upgraded := rk
			if upgraded.RawNumber == "" {
				upgraded.RawNumber = rk.CanonicalNumber
			}
			upgraded.Key = hitRK.Key
			upgraded.CanonicalNumber = hitRK.CanonicalNumber
			variants := append([]string{hitRK.CanonicalNumber, rk.CanonicalNumber}, rk.Variants...)
			seen := make(map[string]struct{}, len(variants))
			deduped := make([]string, 0, len(variants))
			for _, v := range variants {
				if v == "" {
					continue
				}
				if _, ok := seen[v]; !ok {
					seen[v] = struct{}{}
					deduped = append(deduped, v)
				}
			}
			upgraded.Variants = deduped
			return upgraded
		}
	}
	return rk
}

func extractLearnedAliasesAndFormats(rk fusion.RoutingKey, traces []fusion.ProviderTrace) ([]string, map[string]string) {
	if rk.MatchType != fusion.MatchTypePrefix || rk.Key == "" {
		return nil, nil
	}
	aliasSet := make(map[string]struct{})
	addAlias := func(p string) {
		u := strings.ToUpper(strings.TrimSpace(p))
		if u != "" && !strings.EqualFold(u, rk.Key) {
			aliasSet[u] = struct{}{}
		}
	}

	if short, ok := fusion.StripNumericPrefix(rk.Key); ok {
		addAlias(short)
	}
	for _, v := range rk.Variants {
		vrk := fusion.ExtractRoutingKey(v)
		if vrk.MatchType == fusion.MatchTypePrefix {
			addAlias(vrk.Key)
		}
	}

	formats := make(map[string]string)
	for _, pt := range traces {
		if pt.Status != fusion.ProviderStatusHit || pt.QueryUsed == "" {
			continue
		}
		qrk := fusion.ExtractRoutingKey(pt.QueryUsed)
		if qrk.MatchType == fusion.MatchTypePrefix && qrk.Key != "" {
			addAlias(qrk.Key)
			if len(aliasSet) > 0 {
				formats[pt.Provider] = qrk.Key
			}
		}
	}

	var aliases []string
	for a := range aliasSet {
		aliases = append(aliases, a)
	}
	slices.Sort(aliases)
	if len(aliases) == 0 {
		return nil, nil
	}
	if len(formats) == 0 {
		formats = nil
	}
	return aliases, formats
}

func providerAcceptsAnyVariant(p mt.MovieProvider, variants []string) bool {
	for _, v := range variants {
		if providerAcceptsNumber(p, v) {
			return true
		}
	}
	return false
}

func normalizeCompactNumber(s string) string {
	trimmed := number.Trim(s)
	if trimmed == "" {
		trimmed = s
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(trimmed) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func providerAcceptsNumber(p mt.MovieProvider, canonicalNumber string) bool {
	if searcher, ok := p.(mt.MovieSearcher); ok {
		return searcher.NormalizeMovieKeyword(canonicalNumber) != ""
	}
	return p.NormalizeMovieID(canonicalNumber) != ""
}

func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	if goerr.Is(err, mt.ErrInfoNotFound) ||
		goerr.Is(err, mt.ErrInvalidID) ||
		goerr.Is(err, mt.ErrInvalidKeyword) ||
		goerr.Is(err, mt.ErrIncompleteMetadata) {
		return true
	}
	return mterrors.StatusCode(err) == 404
}

func classifyHits(hitSources map[string]*model.MovieInfo, cfg *fusion.Config) (official, community []string) {
	// Follow configured group order first, then remaining alphabetically.
	seen := make(map[string]struct{}, len(hitSources))
	for _, name := range cfg.Groups.Official {
		for k := range hitSources {
			if strings.EqualFold(k, name) {
				official = append(official, k)
				seen[strings.ToLower(k)] = struct{}{}
			}
		}
	}
	for _, name := range cfg.Groups.Community {
		for k := range hitSources {
			if strings.EqualFold(k, name) {
				community = append(community, k)
				seen[strings.ToLower(k)] = struct{}{}
			}
		}
	}
	var rest []string
	for k := range hitSources {
		if _, ok := seen[strings.ToLower(k)]; !ok {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	for _, k := range rest {
		if cfg.ProviderGroup(k) == fusion.GroupCommunity {
			community = append(community, k)
		} else {
			official = append(official, k)
		}
	}
	return official, community
}

func (e *Engine) sortedMovieProviders() []mt.MovieProvider {
	list := make([]mt.MovieProvider, 0, e.movieProviders.Len())
	for _, p := range e.movieProviders.Iterator() {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b mt.MovieProvider) int {
		return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})
	return list
}

func buildNameSet(groups ...[]string) map[string]struct{} {
	m := make(map[string]struct{})
	for _, g := range groups {
		for _, name := range g {
			name = strings.ToLower(strings.TrimSpace(name))
			if name != "" {
				m[name] = struct{}{}
			}
		}
	}
	return m
}

func sortProviderTraces(traces []fusion.ProviderTrace) {
	rank := func(status string) int {
		switch status {
		case fusion.ProviderStatusHit:
			return 0
		case fusion.ProviderStatusCooldown:
			return 1
		case fusion.ProviderStatusError:
			return 2
		case fusion.ProviderStatusMiss:
			return 3
		case fusion.ProviderStatusSkippedFormat:
			return 4
		case fusion.ProviderStatusSkippedRule:
			return 5
		case fusion.ProviderStatusDisabled:
			return 6
		default:
			return 7
		}
	}
	slices.SortStableFunc(traces, func(a, b fusion.ProviderTrace) int {
		if ra, rb := rank(a.Status), rank(b.Status); ra != rb {
			return ra - rb
		}
		return strings.Compare(strings.ToLower(a.Provider), strings.ToLower(b.Provider))
	})
}

func (e *Engine) getFusionMovieInfoFromDB(canonicalID string) (*model.MovieInfo, error) {
	info := &model.MovieInfo{}
	err := e.db.
		Where("provider = ?", fusion.ProviderName).
		Where("id = ? COLLATE NOCASE", canonicalID).
		First(info).Error
	return info, err
}

func (e *Engine) getFusionRecordFromDB(canonicalID string) (*model.FusionRecord, error) {
	rec := &model.FusionRecord{}
	err := e.db.Where("id = ? COLLATE NOCASE", canonicalID).First(rec).Error
	return rec, err
}

func (e *Engine) saveFusionResultToDB(merged *fusion.MergeResult, rulePattern, workingCoverURL, workingCoverProvider, workingThumbURL, workingThumbProvider string) {
	if merged == nil || merged.Movie == nil {
		return
	}
	e.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(merged.Movie)

	rec := &model.FusionRecord{
		ID:                   merged.Movie.ID,
		Number:               merged.Movie.Number,
		RulePattern:          rulePattern,
		SourceIDs:            datatypes.NewJSONType(merged.SourceIDs),
		FieldSources:         datatypes.NewJSONType(merged.FieldSources),
		CoverCandidates:      datatypes.NewJSONSlice(merged.CoverCandidates),
		ThumbCandidates:      datatypes.NewJSONSlice(merged.ThumbCandidates),
		WorkingCoverURL:      workingCoverURL,
		WorkingCoverProvider: workingCoverProvider,
		WorkingThumbURL:      workingThumbURL,
		WorkingThumbProvider: workingThumbProvider,
	}
	e.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(rec)
}

func (e *Engine) updateFusionWorkingImage(canonicalID string, isThumb bool, provider, url string) {
	if canonicalID == "" || url == "" {
		return
	}
	if isThumb {
		e.db.Model(&model.FusionRecord{}).
			Where("id = ? COLLATE NOCASE", canonicalID).
			Updates(map[string]any{
				"working_thumb_url":      url,
				"working_thumb_provider": provider,
			})
	} else {
		e.db.Model(&model.FusionRecord{}).
			Where("id = ? COLLATE NOCASE", canonicalID).
			Updates(map[string]any{
				"working_cover_url":      url,
				"working_cover_provider": provider,
			})
	}
}
