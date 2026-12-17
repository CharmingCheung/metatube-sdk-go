package fusion

import (
	"regexp"
	"strings"

	"github.com/metatube-community/metatube-sdk-go/common/number"
)

var (
	reFC2           = regexp.MustCompile(`(?i)^FC2(?:[-_]?PPV)?[-_]?(\d+)$`)
	reUncensored63  = regexp.MustCompile(`^(\d{6})[-_](\d{3})$`)
	reUncensored62  = regexp.MustCompile(`^(\d{6})[-_](\d{2})$`)
	reHeyzo         = regexp.MustCompile(`(?i)^HEYZO[-_]?(\d+)$`)
	reMyWife        = regexp.MustCompile(`(?i)^MYWIFE[-_]?(\d+)$`)
	reDashPrefix    = regexp.MustCompile(`(?i)^([a-z]{1,6}\d*|\d{2,4}[a-z]{2,6})[-_]([a-z0-9]+)$`)
	reCompactPrefix = regexp.MustCompile(`(?i)^(\d{2,4}[a-z]{2,6}|[a-z]{2,6})(\d{2,5})$`)
	reNumericPrefix = regexp.MustCompile(`^(\d{2,4})([A-Z]{2,8})$`)
)

// KnownShiroutoAliases maps common short shirouto prefixes to their canonical numeric-prefixed MGS forms.
// User-defined routing rules with explicit Aliases always take precedence over this fallback table.
var KnownShiroutoAliases = map[string]string{
	"LUXU":  "259LUXU",
	"GANA":  "200GANA",
	"MIUM":  "300MIUM",
	"MAAN":  "300MAAN",
	"NTK":   "300NTK",
	"ARA":   "261ARA",
	"ORE":   "230ORE",
	"DCV":   "277DCV",
	"JAC":   "390JAC",
	"EVA":   "326EVA",
	"HOI":   "420HOI",
	"MFC":   "435MFC",
	"SIMM":  "345SIMM",
	"SCUTE": "229SCUTE",
	"KNB":   "336KNB",
	"TEN":   "459TEN",
	"SQB":   "328SQB",
	"HMDN":  "516HMDN",
}

// RoutingKey describes the normalized canonical movie number, routing key, and equivalent query variants.
type RoutingKey struct {
	CanonicalNumber string   `json:"canonical_number"`
	RawNumber       string   `json:"raw_number,omitempty"`
	Key             string   `json:"key"`
	Suffix          string   `json:"suffix,omitempty"`
	MatchType       string   `json:"match_type"`
	Variants        []string `json:"variants,omitempty"`
}

// ExtractRoutingKey normalizes a raw movie keyword/number and extracts a prefix or regex routing key.
func ExtractRoutingKey(raw string) RoutingKey {
	trimmed := strings.TrimSpace(number.Trim(raw))
	if trimmed == "" {
		trimmed = strings.TrimSpace(raw)
	}
	if trimmed == "" {
		return RoutingKey{}
	}

	if m := reFC2.FindStringSubmatch(trimmed); len(m) == 2 {
		cn := "FC2-" + m[1]
		return RoutingKey{
			CanonicalNumber: cn,
			Key:             "FC2",
			Suffix:          m[1],
			MatchType:       MatchTypePrefix,
			Variants:        []string{cn},
		}
	}
	if m := reUncensored63.FindStringSubmatch(trimmed); len(m) == 3 {
		cn := m[1] + "-" + m[2]
		return RoutingKey{
			CanonicalNumber: cn,
			Key:             `^\d{6}[-_]\d{3}$`,
			Suffix:          m[2],
			MatchType:       MatchTypeRegex,
			Variants:        []string{cn},
		}
	}
	if m := reUncensored62.FindStringSubmatch(trimmed); len(m) == 3 {
		cn := m[1] + "-" + m[2]
		return RoutingKey{
			CanonicalNumber: cn,
			Key:             `^\d{6}[-_]\d{2}$`,
			Suffix:          m[2],
			MatchType:       MatchTypeRegex,
			Variants:        []string{cn},
		}
	}
	if m := reHeyzo.FindStringSubmatch(trimmed); len(m) == 2 {
		cn := "HEYZO-" + m[1]
		return RoutingKey{
			CanonicalNumber: cn,
			Key:             "HEYZO",
			Suffix:          m[1],
			MatchType:       MatchTypePrefix,
			Variants:        []string{cn},
		}
	}
	if m := reMyWife.FindStringSubmatch(trimmed); len(m) == 2 {
		cn := "MYWIFE-" + m[1]
		return RoutingKey{
			CanonicalNumber: cn,
			Key:             "MYWIFE",
			Suffix:          m[1],
			MatchType:       MatchTypePrefix,
			Variants:        []string{cn},
		}
	}
	if m := reDashPrefix.FindStringSubmatch(trimmed); len(m) == 3 {
		return buildPrefixRoutingKey(strings.ToUpper(m[1]), strings.ToUpper(m[2]))
	}
	if m := reCompactPrefix.FindStringSubmatch(trimmed); len(m) == 3 {
		return buildPrefixRoutingKey(strings.ToUpper(m[1]), strings.ToUpper(m[2]))
	}

	upper := strings.ToUpper(trimmed)
	return RoutingKey{
		CanonicalNumber: upper,
		Variants:        []string{upper},
	}
}

func buildPrefixRoutingKey(prefix, suffix string) RoutingKey {
	cn := prefix + "-" + suffix
	variants := []string{cn}
	// If prefix has leading 2-4 digits (e.g. 259LUXU), automatically include the stripped alias (LUXU-1843).
	if short, ok := StripNumericPrefix(prefix); ok {
		variants = append(variants, short+"-"+suffix)
	}
	return RoutingKey{
		CanonicalNumber: cn,
		RawNumber:       cn,
		Key:             prefix,
		Suffix:          suffix,
		MatchType:       MatchTypePrefix,
		Variants:        dedupeStrings(variants),
	}
}

// StripNumericPrefix converts "259LUXU" -> ("LUXU", true).
func StripNumericPrefix(prefix string) (string, bool) {
	m := reNumericPrefix.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(prefix)))
	if len(m) == 3 {
		return m[2], true
	}
	return "", false
}

// ResolveRouting matches a RoutingKey against cfg rules (including prefix Aliases and regex SHORT=FULL Aliases)
// and built-in shirouto aliases, returning the canonicalized RoutingKey (full canonical number + all variants) and matched rule if any.
func ResolveRouting(cfg *Config, rk RoutingKey) (RoutingKey, *RoutingRule, bool) {
	if rk.CanonicalNumber == "" {
		return rk, nil, false
	}

	// 1. Check regex rules with explicit "SHORT=FULL" alias mappings (e.g. "LUXU=259LUXU").
	if rk.MatchType == MatchTypePrefix && rk.Suffix != "" && cfg != nil {
		if upgraded, ok := expandFromRegexAliases(cfg, rk); ok {
			if rule, matched := MatchRule(cfg, upgraded); matched {
				return applyRuleCanonicalization(upgraded, rule), rule, true
			}
			rk = upgraded
		}
	}

	// 2. Try matching user/preset rules directly (including prefix rule Aliases).
	if rule, ok := MatchRule(cfg, rk); ok {
		return applyRuleCanonicalization(rk, rule), rule, true
	}

	// 3. Fallback: check built-in known shirouto alias table (e.g. LUXU -> 259LUXU).
	if rk.MatchType == MatchTypePrefix && rk.Suffix != "" {
		if canonicalPrefix, ok := KnownShiroutoAliases[strings.ToUpper(rk.Key)]; ok {
			upgraded := RoutingKey{
				CanonicalNumber: canonicalPrefix + "-" + rk.Suffix,
				RawNumber:       rk.CanonicalNumber,
				Key:             canonicalPrefix,
				Suffix:          rk.Suffix,
				MatchType:       MatchTypePrefix,
				Variants:        dedupeStrings([]string{canonicalPrefix + "-" + rk.Suffix, rk.CanonicalNumber}),
			}
			if rule, matched := MatchRule(cfg, upgraded); matched {
				return applyRuleCanonicalization(upgraded, rule), rule, true
			}
			return upgraded, nil, false
		}
	}

	return rk, nil, false
}

// expandFromRegexAliases expands a short prefix using "SHORT=FULL" mappings defined on regex rules.
func expandFromRegexAliases(cfg *Config, rk RoutingKey) (RoutingKey, bool) {
	keyUpper := strings.ToUpper(rk.Key)
	for i := range cfg.Rules {
		r := &cfg.Rules[i]
		if r.MatchType != MatchTypeRegex || len(r.Aliases) == 0 {
			continue
		}
		for _, entry := range r.Aliases {
			shortP, fullP, ok := parseAliasPair(entry)
			if !ok {
				continue
			}
			if shortP == keyUpper {
				out := rk
				if out.RawNumber == "" {
					out.RawNumber = rk.CanonicalNumber
				}
				out.Key = fullP
				out.CanonicalNumber = fullP + "-" + rk.Suffix
				out.Variants = dedupeStrings(append([]string{out.CanonicalNumber, shortP + "-" + rk.Suffix}, rk.Variants...))
				return out, true
			}
			if fullP == keyUpper {
				out := rk
				out.Variants = dedupeStrings(append([]string{rk.CanonicalNumber, shortP + "-" + rk.Suffix}, rk.Variants...))
				return out, true
			}
		}
	}
	return rk, false
}

func parseAliasPair(entry string) (shortPrefix, fullPrefix string, ok bool) {
	left, right, found := strings.Cut(entry, "=")
	if !found {
		return "", "", false
	}
	shortPrefix = strings.ToUpper(strings.TrimSpace(left))
	fullPrefix = strings.ToUpper(strings.TrimSpace(right))
	if shortPrefix == "" || fullPrefix == "" || shortPrefix == fullPrefix {
		return "", "", false
	}
	return shortPrefix, fullPrefix, true
}

func applyRuleCanonicalization(rk RoutingKey, rule *RoutingRule) RoutingKey {
	if rule == nil || rk.Suffix == "" {
		return rk
	}

	out := rk
	if out.RawNumber == "" {
		out.RawNumber = rk.CanonicalNumber
	}

	if rule.MatchType == MatchTypeRegex {
		variants := []string{out.CanonicalNumber}
		for _, entry := range rule.Aliases {
			if shortP, fullP, ok := parseAliasPair(entry); ok {
				if strings.EqualFold(out.Key, shortP) {
					out.Key = fullP
					out.CanonicalNumber = fullP + "-" + rk.Suffix
					variants = append([]string{out.CanonicalNumber, shortP + "-" + rk.Suffix}, variants...)
				} else if strings.EqualFold(out.Key, fullP) {
					variants = append(variants, shortP+"-"+rk.Suffix)
				}
			}
		}
		if short, ok := StripNumericPrefix(out.Key); ok {
			variants = append(variants, short+"-"+rk.Suffix)
		}
		variants = append(variants, rk.Variants...)
		out.Variants = dedupeStrings(variants)
		return out
	}

	if rule.MatchType != MatchTypePrefix {
		return rk
	}
	canonicalPrefix := strings.ToUpper(strings.TrimSpace(rule.Pattern))
	if canonicalPrefix == "" {
		return rk
	}

	out.Key = canonicalPrefix
	out.CanonicalNumber = canonicalPrefix + "-" + rk.Suffix

	variants := []string{out.CanonicalNumber}
	for _, a := range rule.Aliases {
		au := strings.ToUpper(strings.TrimSpace(a))
		if au != "" && !strings.Contains(au, "=") {
			variants = append(variants, au+"-"+rk.Suffix)
		}
	}
	if short, ok := StripNumericPrefix(canonicalPrefix); ok {
		variants = append(variants, short+"-"+rk.Suffix)
	}
	if out.RawNumber != "" {
		variants = append(variants, out.RawNumber)
	}
	variants = append(variants, rk.Variants...)
	out.Variants = dedupeStrings(variants)
	return out
}

// BuildProviderQueries returns the ordered query strings to try for a specific provider.
// Supports concrete prefixes as well as dynamic "{full}" and "{short}" templates on both prefix and regex rules.
func BuildProviderQueries(providerName string, rk RoutingKey, rule *RoutingRule) []string {
	var ordered []string
	if rule != nil && len(rule.ProviderFormats) > 0 && rk.Suffix != "" {
		for pName, fmtSpec := range rule.ProviderFormats {
			if !strings.EqualFold(pName, providerName) {
				continue
			}
			spec := strings.TrimSpace(fmtSpec)
			switch strings.ToLower(spec) {
			case "":
				// ignore
			case FormatFull:
				if rk.CanonicalNumber != "" {
					ordered = append(ordered, rk.CanonicalNumber)
				}
			case FormatShort:
				if shortNum := resolveShortVariant(rk, rule); shortNum != "" {
					ordered = append(ordered, shortNum)
				}
			default:
				ordered = append(ordered, strings.ToUpper(spec)+"-"+rk.Suffix)
			}
			break
		}
	}
	if rk.CanonicalNumber != "" {
		ordered = append(ordered, rk.CanonicalNumber)
	}
	ordered = append(ordered, rk.Variants...)
	return dedupeStrings(ordered)
}

func resolveShortVariant(rk RoutingKey, rule *RoutingRule) string {
	if rk.Suffix == "" {
		return ""
	}
	// 1. Check explicit SHORT=FULL mapping on regex rule.
	if rule != nil {
		for _, entry := range rule.Aliases {
			if shortP, fullP, ok := parseAliasPair(entry); ok && strings.EqualFold(fullP, rk.Key) {
				return shortP + "-" + rk.Suffix
			}
		}
		// 2. Check plain alias on prefix rule.
		if rule.MatchType == MatchTypePrefix {
			for _, a := range rule.Aliases {
				au := strings.ToUpper(strings.TrimSpace(a))
				if au != "" && !strings.Contains(au, "=") {
					return au + "-" + rk.Suffix
				}
			}
		}
	}
	// 3. Strip leading 2-4 digits from canonical prefix (e.g. 259LUXU -> LUXU).
	if short, ok := StripNumericPrefix(rk.Key); ok {
		return short + "-" + rk.Suffix
	}
	return rk.CanonicalNumber
}

// MatchRule finds the best matching routing rule for a movie number (checking Pattern and Aliases).
// Precedence:
// 1. Exact prefix match (Pattern or Alias; manual > auto > preset, longest prefix wins)
// 2. Regex match (manual > auto > preset)
func MatchRule(cfg *Config, rk RoutingKey) (*RoutingRule, bool) {
	if cfg == nil || rk.CanonicalNumber == "" {
		return nil, false
	}

	var best *RoutingRule
	bestScore := -1

	for i := range cfg.Rules {
		r := &cfg.Rules[i]
		matched := false
		specificity := 0

		switch r.MatchType {
		case MatchTypePrefix:
			if rk.MatchType == MatchTypePrefix && strings.EqualFold(r.Pattern, rk.Key) {
				matched = true
				specificity = 2000 + len(r.Pattern)
			} else if rk.MatchType == MatchTypePrefix && containsFold(r.Aliases, rk.Key) {
				matched = true
				specificity = 1900 + len(rk.Key)
			} else if strings.HasPrefix(strings.ToUpper(rk.CanonicalNumber), strings.ToUpper(r.Pattern)+"-") {
				matched = true
				specificity = 1500 + len(r.Pattern)
			} else {
				for _, alias := range r.Aliases {
					if alias != "" && strings.HasPrefix(strings.ToUpper(rk.CanonicalNumber), strings.ToUpper(alias)+"-") {
						matched = true
						specificity = 1400 + len(alias)
						break
					}
				}
			}
		case MatchTypeRegex:
			re, err := regexp.Compile("(?i)" + r.Pattern)
			if err == nil {
				for _, cand := range append([]string{rk.CanonicalNumber}, rk.Variants...) {
					if cand != "" && re.MatchString(cand) {
						matched = true
						specificity = 1000 + len(r.Pattern)
						break
					}
				}
			}
		}

		if !matched {
			continue
		}

		originBonus := 0
		switch r.Origin {
		case OriginManual:
			originBonus = 300
		case OriginAuto:
			originBonus = 200
		case OriginPreset:
			originBonus = 100
		}
		if r.Locked {
			originBonus += 50
		}

		score := specificity + originBonus
		if score > bestScore {
			bestScore = score
			cp := *r
			best = &cp
		}
	}

	return best, best != nil
}
