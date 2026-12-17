package fusion

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

// Store manages the thread-safe fusion configuration with optional atomic YAML persistence.
type Store struct {
	mu     sync.RWMutex
	path   string
	config *Config
}

// NewStore creates a fusion config store.
// If path is non-empty and the file exists, it loads from disk.
// If path is non-empty and the file does not exist, it creates the file with DefaultConfig().
// If path is empty, it runs in-memory with DefaultConfig().
func NewStore(path string) (*Store, error) {
	s := &Store{
		path:   strings.TrimSpace(path),
		config: DefaultConfig(),
	}
	if s.path == "" {
		s.config.Normalize()
		return s, nil
	}

	if _, err := os.Stat(s.path); err == nil {
		if err := s.Reload(); err != nil {
			return nil, err
		}
		return s, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat fusion config %q: %w", s.path, err)
	}

	s.config.Normalize()
	if err := s.saveLocked(); err != nil {
		return nil, fmt.Errorf("initialize fusion config %q: %w", s.path, err)
	}
	return s, nil
}

// Path returns the configured YAML file path (empty if in-memory only).
func (s *Store) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

// Persisted returns true when a disk config path is configured.
func (s *Store) Persisted() bool {
	return s.Path() != ""
}

// Get returns a deep copy of the current configuration.
func (s *Store) Get() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config.Clone()
}

// Reload reloads the configuration from disk.
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("read fusion config %q: %w", s.path, err)
	}
	cfg := DefaultConfig()
	// Clear preset rules before unmarshaling so deleted rules stay deleted.
	cfg.Rules = nil
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return fmt.Errorf("parse fusion config %q: %w", s.path, err)
	}
	if err := ValidateConfig(cfg); err != nil {
		return err
	}
	cfg.Normalize()
	s.config = cfg
	return nil
}

// Replace replaces the entire configuration and persists atomically to disk.
func (s *Store) Replace(next *Config) (*Config, error) {
	if next == nil {
		return nil, fmt.Errorf("config must not be nil")
	}
	cp := next.Clone()
	cp.Normalize()
	if err := ValidateConfig(cp); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.config
	s.config = cp
	if err := s.saveLocked(); err != nil {
		s.config = prev
		return nil, err
	}
	return s.config.Clone(), nil
}

// UpsertRule inserts or updates a routing rule by ID (or by match_type+pattern if ID is empty) and persists.
func (s *Store) UpsertRule(rule RoutingRule) (RoutingRule, error) {
	rule.Pattern = strings.TrimSpace(rule.Pattern)
	if rule.Pattern == "" {
		return RoutingRule{}, fmt.Errorf("rule pattern is required")
	}
	if rule.MatchType == "" {
		rule.MatchType = MatchTypePrefix
	}
	if rule.MatchType != MatchTypePrefix && rule.MatchType != MatchTypeRegex {
		return RoutingRule{}, fmt.Errorf("invalid match_type %q", rule.MatchType)
	}
	if rule.MatchType == MatchTypePrefix {
		rule.Pattern = strings.ToUpper(rule.Pattern)
	} else {
		if _, err := regexp.Compile("(?i)" + rule.Pattern); err != nil {
			return RoutingRule{}, fmt.Errorf("invalid regex pattern %q: %w", rule.Pattern, err)
		}
	}
	if rule.Origin == "" {
		rule.Origin = OriginManual
	}
	if rule.ID == "" {
		rule.ID = makeRuleID(rule.MatchType, rule.Pattern)
	}
	rule.Aliases = normalizeUpperAliases(rule.Aliases, rule.Pattern)
	rule.ProviderFormats = normalizeProviderFormats(rule.ProviderFormats)
	rule.Official = dedupeNames(rule.Official)
	rule.Community = dedupeNames(rule.Community)
	rule.SampleNumbers = dedupeStrings(rule.SampleNumbers)
	rule.UpdatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.config.Clone()
	idx := -1
	for i, existing := range s.config.Rules {
		if existing.ID == rule.ID ||
			(existing.MatchType == rule.MatchType && strings.EqualFold(existing.Pattern, rule.Pattern)) {
			idx = i
			if rule.ID == "" {
				rule.ID = existing.ID
			}
			if rule.HitCount == 0 {
				rule.HitCount = existing.HitCount
			}
			if len(rule.SampleNumbers) == 0 {
				rule.SampleNumbers = slices.Clone(existing.SampleNumbers)
			}
			break
		}
	}
	if idx >= 0 {
		s.config.Rules[idx] = rule
	} else {
		s.config.Rules = append(s.config.Rules, rule)
	}
	if err := s.saveLocked(); err != nil {
		s.config = prev
		return RoutingRule{}, err
	}
	return rule, nil
}

// DeleteRule removes a routing rule by ID and persists.
func (s *Store) DeleteRule(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("rule id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, r := range s.config.Rules {
		if r.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("rule %q not found", id)
	}
	prev := s.config.Clone()
	s.config.Rules = append(s.config.Rules[:idx], s.config.Rules[idx+1:]...)
	if err := s.saveLocked(); err != nil {
		s.config = prev
		return err
	}
	return nil
}

// LearnRule records a discovered routing rule when auto-learning is enabled.
// Returns (action, rule, error) where action is "auto_created", "auto_updated", or "".
func (s *Store) LearnRule(
	pattern, matchType, sampleNumber string,
	hitOfficial, hitCommunity []string,
	aliases []string,
	providerFormats map[string]string,
) (string, *RoutingRule, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || (len(hitOfficial) == 0 && len(hitCommunity) == 0) {
		return "", nil, nil
	}
	if matchType == "" {
		matchType = MatchTypePrefix
	}
	if matchType == MatchTypePrefix {
		pattern = strings.ToUpper(pattern)
	}
	aliases = normalizeUpperAliases(aliases, pattern)
	providerFormats = normalizeProviderFormats(providerFormats)

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.config.AutoLearn {
		return "", nil, nil
	}

	now := time.Now().UTC()
	for i := range s.config.Rules {
		existing := &s.config.Rules[i]
		if existing.MatchType == matchType && strings.EqualFold(existing.Pattern, pattern) {
			// Locked or manual rules are never overwritten by auto-learning.
			if existing.Locked || existing.Origin == OriginManual {
				return "", existing, nil
			}
			mergedOff := dedupeNames(append(slices.Clone(existing.Official), hitOfficial...))
			mergedCom := dedupeNames(append(slices.Clone(existing.Community), hitCommunity...))
			mergedAliases := normalizeUpperAliases(append(slices.Clone(existing.Aliases), aliases...), pattern)
			mergedFormats := make(map[string]string, len(existing.ProviderFormats)+len(providerFormats))
			for k, v := range existing.ProviderFormats {
				mergedFormats[k] = v
			}
			for k, v := range providerFormats {
				if _, exists := mergedFormats[k]; !exists {
					mergedFormats[k] = v
				}
			}
			if len(mergedFormats) == 0 {
				mergedFormats = nil
			}
			samples := appendSample(existing.SampleNumbers, sampleNumber, 5)
			changed := !slices.Equal(existing.Official, mergedOff) ||
				!slices.Equal(existing.Community, mergedCom) ||
				!slices.Equal(existing.Aliases, mergedAliases) ||
				!slices.Equal(existing.SampleNumbers, samples)

			prev := s.config.Clone()
			existing.Official = mergedOff
			existing.Community = mergedCom
			existing.Aliases = mergedAliases
			existing.ProviderFormats = mergedFormats
			existing.SampleNumbers = samples
			existing.HitCount++
			existing.UpdatedAt = now
			if err := s.saveLocked(); err != nil {
				s.config = prev
				return "", nil, err
			}
			cp := *existing
			if changed {
				return "auto_updated", &cp, nil
			}
			return "matched", &cp, nil
		}
	}

	newRule := RoutingRule{
		ID:              makeRuleID(matchType, pattern),
		Pattern:         pattern,
		MatchType:       matchType,
		Aliases:         aliases,
		ProviderFormats: providerFormats,
		Origin:          OriginAuto,
		Locked:          false,
		Official:        dedupeNames(hitOfficial),
		Community:       dedupeNames(hitCommunity),
		Note:            "自动探测入库",
		HitCount:        1,
		SampleNumbers:   appendSample(nil, sampleNumber, 5),
		UpdatedAt:       now,
	}
	prev := s.config.Clone()
	s.config.Rules = append(s.config.Rules, newRule)
	if err := s.saveLocked(); err != nil {
		s.config = prev
		return "", nil, err
	}
	return "auto_created", &newRule, nil
}

// RecordHit increments HitCount and adds a sample number for a matched rule without modifying its providers.
func (s *Store) RecordHit(ruleID, sampleNumber string) {
	if ruleID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.config.Rules {
		if s.config.Rules[i].ID == ruleID {
			s.config.Rules[i].HitCount++
			s.config.Rules[i].SampleNumbers = appendSample(s.config.Rules[i].SampleNumbers, sampleNumber, 5)
			s.config.Rules[i].UpdatedAt = time.Now().UTC()
			_ = s.saveLocked()
			return
		}
	}
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config directory %q: %w", dir, err)
	}
	data, err := yaml.Marshal(s.config)
	if err != nil {
		return fmt.Errorf("marshal fusion config: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".fusion-*.yaml.tmp")
	if err != nil {
		return fmt.Errorf("create temp fusion config: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp fusion config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("sync temp fusion config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp fusion config: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace fusion config %q: %w", s.path, err)
	}
	return nil
}

// ValidateConfig checks rule regexes and field modes.
func ValidateConfig(cfg *Config) error {
	for _, r := range cfg.Rules {
		p := strings.TrimSpace(r.Pattern)
		if p == "" {
			return fmt.Errorf("routing rule %q has empty pattern", r.ID)
		}
		if r.MatchType == MatchTypeRegex {
			if _, err := regexp.Compile("(?i)" + p); err != nil {
				return fmt.Errorf("routing rule %q invalid regex %q: %w", r.ID, p, err)
			}
		}
	}
	return nil
}

func appendSample(existing []string, sample string, max int) []string {
	sample = strings.TrimSpace(sample)
	if sample == "" {
		return slices.Clone(existing)
	}
	out := make([]string, 0, min(len(existing)+1, max))
	out = append(out, sample)
	for _, s := range existing {
		if strings.EqualFold(s, sample) {
			continue
		}
		if len(out) >= max {
			break
		}
		out = append(out, s)
	}
	return out
}
