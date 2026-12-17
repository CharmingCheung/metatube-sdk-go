package fusion

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"

	"github.com/metatube-community/metatube-sdk-go/model"
)

func TestExtractRoutingKey(t *testing.T) {
	cases := []struct {
		raw       string
		canonical string
		key       string
		matchType string
	}{
		{"ABW-123", "ABW-123", "ABW", MatchTypePrefix},
		{"abw123.mp4", "ABW-123", "ABW", MatchTypePrefix},
		{"300MIUM-1024-C", "300MIUM-1024", "300MIUM", MatchTypePrefix},
		{"FC2-PPV-4001234", "FC2-4001234", "FC2", MatchTypePrefix},
		{"010123-001", "010123-001", `^\d{6}[-_]\d{3}$`, MatchTypeRegex},
		{"HEYZO-3210", "HEYZO-3210", "HEYZO", MatchTypePrefix},
		{"MYWIFE-1234", "MYWIFE-1234", "MYWIFE", MatchTypePrefix},
	}

	for _, tc := range cases {
		rk := ExtractRoutingKey(tc.raw)
		assert.Equal(t, tc.canonical, rk.CanonicalNumber, "raw=%s", tc.raw)
		assert.Equal(t, tc.key, rk.Key, "raw=%s", tc.raw)
		assert.Equal(t, tc.matchType, rk.MatchType, "raw=%s", tc.raw)
	}
}

func TestMatchRuleAndPriority(t *testing.T) {
	cfg := DefaultConfig()

	// Preset prefix rule for ABW.
	rk := ExtractRoutingKey("ABW-456")
	rule, ok := MatchRule(cfg, rk)
	require.True(t, ok)
	assert.Equal(t, "ABW", rule.Pattern)
	assert.Equal(t, []string{"MGS", "FANZA"}, rule.Official)

	// Preset MGS shirouto regex rule handles BOTH 300MIUM-1024/MIUM-1024 and 259LUXU-1843/LUXU-1843 with {full}/{short}!
	rkShiro, rule, ok := ResolveRouting(cfg, ExtractRoutingKey("MIUM-1024"))
	require.True(t, ok)
	assert.Equal(t, "300MIUM-1024", rkShiro.CanonicalNumber)
	assert.Equal(t, "preset-mgs-shirouto", rule.ID)
	assert.Contains(t, rkShiro.Variants, "300MIUM-1024")
	assert.Contains(t, rkShiro.Variants, "MIUM-1024")
	assert.Equal(t, []string{"MIUM-1024", "300MIUM-1024"}, BuildProviderQueries("JavBus", rkShiro, rule))
	assert.Equal(t, []string{"300MIUM-1024", "MIUM-1024"}, BuildProviderQueries("MGS", rkShiro, rule))

	// LUXU-1843 -> 259LUXU-1843 via regex rule's LUXU=259LUXU alias + {full}/{short} provider_formats.
	rkLuxu, luxuRule, ok := ResolveRouting(cfg, ExtractRoutingKey("LUXU-1843"))
	require.True(t, ok)
	assert.Equal(t, "259LUXU-1843", rkLuxu.CanonicalNumber)
	assert.Equal(t, "preset-mgs-shirouto", luxuRule.ID)
	assert.Equal(t, []string{"LUXU-1843", "259LUXU-1843"}, BuildProviderQueries("JavBus", rkLuxu, luxuRule))
	assert.Equal(t, []string{"259LUXU-1843", "LUXU-1843"}, BuildProviderQueries("MGS", rkLuxu, luxuRule))

	// Adding an auto-learned exact prefix rule for 300NTK overrides regex.
	rkNtk := ExtractRoutingKey("300NTK-500")
	cfg.Rules = append(cfg.Rules, RoutingRule{
		ID:        "auto-300ntk",
		Pattern:   "300NTK",
		MatchType: MatchTypePrefix,
		Origin:    OriginAuto,
		Official:  []string{"MGS"},
		Community: []string{"AVBASE"},
	})
	rule, ok = MatchRule(cfg, rkNtk)
	require.True(t, ok)
	assert.Equal(t, "auto-300ntk", rule.ID)

	// Manual rule beats auto rule for same prefix.
	cfg.Rules = append(cfg.Rules, RoutingRule{
		ID:        "manual-300ntk",
		Pattern:   "300NTK",
		MatchType: MatchTypePrefix,
		Origin:    OriginManual,
		Locked:    true,
		Official:  []string{"MGS", "FANZA"},
		Community: []string{"AVBASE", "JavBus"},
	})
	rule, ok = MatchRule(cfg, rkNtk)
	require.True(t, ok)
	assert.Equal(t, "manual-300ntk", rule.ID)
}

func TestStorePersistenceAndAutoLearn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config", "fusion.yaml")

	store, err := NewStore(path)
	require.NoError(t, err)
	assert.True(t, store.Persisted())
	_, err = os.Stat(path)
	require.NoError(t, err)

	// Auto-learn a new prefix.
	action, learned, err := store.LearnRule("SSIS", MatchTypePrefix, "SSIS-001", []string{"FANZA"}, []string{"AVBASE", "JAVBus"}, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "auto_created", action)
	require.NotNil(t, learned)
	assert.Equal(t, OriginAuto, learned.Origin)

	// Reload from disk and verify persisted.
	store2, err := NewStore(path)
	require.NoError(t, err)
	rule, ok := MatchRule(store2.Get(), ExtractRoutingKey("SSIS-999"))
	require.True(t, ok)
	assert.Equal(t, "SSIS", rule.Pattern)
	assert.Equal(t, []string{"FANZA"}, rule.Official)
	assert.Equal(t, []string{"AVBASE", "JAVBus"}, rule.Community)

	// Lock the rule manually and ensure auto-learn does NOT overwrite it.
	rule.Origin = OriginManual
	rule.Locked = true
	rule.Official = []string{"FANZA"}
	rule.Community = []string{"AVBASE"}
	_, err = store2.UpsertRule(*rule)
	require.NoError(t, err)

	action, _, err = store2.LearnRule("SSIS", MatchTypePrefix, "SSIS-002", []string{"MGS"}, []string{"JAV321"}, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, action)
	rechecked, _ := MatchRule(store2.Get(), ExtractRoutingKey("SSIS-002"))
	assert.Equal(t, []string{"FANZA"}, rechecked.Official)
	assert.Equal(t, []string{"AVBASE"}, rechecked.Community)
}

func TestMergeFieldPolicy(t *testing.T) {
	cfg := DefaultConfig()
	rule, _ := MatchRule(cfg, ExtractRoutingKey("ABW-123"))

	sources := map[string]*model.MovieInfo{
		"MGS": {
			ID:          "ABW-123",
			Number:      "ABW-123",
			Provider:    "MGS",
			Title:       "Official MGS Title",
			Summary:     "Detailed official plot summary from MGS.",
			Actors:      pq.StringArray{"Amateur Alias"},
			CoverURL:    "https://mgs.example/cover.jpg",
			BigCoverURL: "https://mgs.example/big_cover.jpg",
			Genres:      pq.StringArray{"OfficialTag", "SharedTag"},
			Maker:       "Prestige",
			Runtime:     120,
			ReleaseDate: datatypes.Date(time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)),
			Homepage:    "https://mgs.example/abw-123",
		},
		"AVBASE": {
			ID:       "abw-123",
			Number:   "ABW-123",
			Provider: "AVBASE",
			Title:    "AVBASE Title",
			Summary:  "",
			Actors:   pq.StringArray{"Real Actress Name"},
			CoverURL: "https://avbase.example/cover.jpg",
			Genres:   pq.StringArray{"SharedTag", "CommunityTag"},
			Homepage: "https://avbase.example/works/abw-123",
		},
	}

	res := Merge("ABW-123", rule, cfg, sources)
	require.NotNil(t, res.Movie)

	// Community wins actors (real actress name), official wins summary & title.
	assert.Equal(t, pq.StringArray{"Real Actress Name"}, res.Movie.Actors)
	assert.Equal(t, "AVBASE", res.FieldSources["actors"])

	assert.Equal(t, "Detailed official plot summary from MGS.", res.Movie.Summary)
	assert.Equal(t, "MGS", res.FieldSources["summary"])

	assert.Equal(t, "Official MGS Title", res.Movie.Title)
	assert.Equal(t, "MGS", res.FieldSources["title"])

	// Genres merged uniquely.
	assert.Equal(t, pq.StringArray{"OfficialTag", "SharedTag", "CommunityTag"}, res.Movie.Genres)

	// Cover candidates preserve official big_cover -> official cover -> community cover order.
	require.Len(t, res.CoverCandidates, 3)
	assert.Equal(t, "https://mgs.example/big_cover.jpg", res.CoverCandidates[0].URL)
	assert.Equal(t, "https://mgs.example/cover.jpg", res.CoverCandidates[1].URL)
	assert.Equal(t, "https://avbase.example/cover.jpg", res.CoverCandidates[2].URL)
}
