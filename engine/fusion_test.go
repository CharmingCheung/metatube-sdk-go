package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/metatube-community/metatube-sdk-go/collection/maps"
	"github.com/metatube-community/metatube-sdk-go/database"
	"github.com/metatube-community/metatube-sdk-go/fusion"
	"github.com/metatube-community/metatube-sdk-go/model"
	mt "github.com/metatube-community/metatube-sdk-go/provider"
)

type stubMovieProvider struct {
	name      string
	priority  float64
	baseURL   *url.URL
	accept    func(string) string
	movies    map[string]*model.MovieInfo
	callCount int
}

func (s *stubMovieProvider) Name() string               { return s.name }
func (s *stubMovieProvider) Priority() float64          { return s.priority }
func (s *stubMovieProvider) SetPriority(v float64)      { s.priority = v }
func (s *stubMovieProvider) Language() language.Tag     { return language.Japanese }
func (s *stubMovieProvider) URL() *url.URL              { return s.baseURL }
func (s *stubMovieProvider) NormalizeMovieID(id string) string {
	if s.accept != nil {
		return s.accept(id)
	}
	return strings.ToUpper(id)
}
func (s *stubMovieProvider) ParseMovieIDFromURL(rawURL string) (string, error) { return "", mt.ErrInvalidURL }
func (s *stubMovieProvider) GetMovieInfoByURL(rawURL string) (*model.MovieInfo, error) {
	return nil, mt.ErrInvalidURL
}
func (s *stubMovieProvider) GetMovieInfoByID(id string) (*model.MovieInfo, error) {
	s.callCount++
	if m, ok := s.movies[strings.ToUpper(id)]; ok {
		cp := *m
		return &cp, nil
	}
	return nil, mt.ErrInfoNotFound
}

func makeTestJPEG(w, h int, colorful bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if colorful {
				img.Set(x, y, color.RGBA{
					R: uint8((x * 255) / w),
					G: uint8((y * 255) / h),
					B: uint8(((x + y) * 127) / (w + h)),
					A: 255,
				})
			} else {
				// Monochrome white box placeholder (like NOW PRINTING)
				img.Set(x, y, color.RGBA{R: 248, G: 248, B: 248, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes()
}

func newFusionTestEngine(t *testing.T, providers []*stubMovieProvider) (*Engine, string) {
	t.Helper()
	db, err := database.Open(&database.Config{DSN: "", DisableAutomaticPing: true})
	require.NoError(t, err)

	cfgPath := filepath.Join(t.TempDir(), "fusion.yaml")
	app := New(db, WithFusionConfigPath(cfgPath))
	require.NoError(t, app.DBAutoMigrate(true))

	// Replace providers with controlled test stubs.
	app.movieProviders = maps.NewCaseInsensitiveMap[mt.MovieProvider]()
	for _, p := range providers {
		app.movieProviders.Set(p.Name(), p)
	}
	return app, cfgPath
}

func TestFusionColdStartAutoLearnAndImageFallback(t *testing.T) {
	goodImgBytes := makeTestJPEG(800, 538, true)
	placeholderBytes := makeTestJPEG(800, 538, false)

	imgServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/broken.jpg":
			w.WriteHeader(http.StatusNotFound)
		case "/placeholder.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(placeholderBytes)
		case "/good.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(goodImgBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer imgServer.Close()

	uOff, _ := url.Parse("https://fanza.test")
	uCom, _ := url.Parse("https://avbase.test")
	uUnc, _ := url.Parse("https://1pondo.test")

	pOfficial := &stubMovieProvider{
		name:     "FANZA",
		priority: 10,
		baseURL:  uOff,
		movies: map[string]*model.MovieInfo{
			"XYZ-001": {
				ID:       "XYZ-001",
				Number:   "XYZ-001",
				Provider: "FANZA",
				Title:    "Official Rich Title",
				Summary:  "Complete official plot summary from FANZA.",
				Actors:   pq.StringArray{"Random Amateur Name"},
				CoverURL: imgServer.URL + "/broken.jpg",
				Homepage: "https://fanza.test/xyz-001",
			},
			"XYZ-002": {
				ID:       "XYZ-002",
				Number:   "XYZ-002",
				Provider: "FANZA",
				Title:    "Second Official Title",
				Summary:  "Second official summary.",
				Actors:   pq.StringArray{"Random Name 2"},
				CoverURL: imgServer.URL + "/placeholder.jpg",
				Homepage: "https://fanza.test/xyz-002",
			},
		},
	}

	pCommunity := &stubMovieProvider{
		name:     "AVBASE",
		priority: 8,
		baseURL:  uCom,
		movies: map[string]*model.MovieInfo{
			"XYZ-001": {
				ID:       "xyz-001",
				Number:   "XYZ-001",
				Provider: "AVBASE",
				Title:    "Community Short Title",
				Summary:  "",
				Actors:   pq.StringArray{"Canonical Real Actress"},
				CoverURL: imgServer.URL + "/good.jpg",
				Homepage: "https://avbase.test/xyz-001",
			},
			"XYZ-002": {
				ID:       "xyz-002",
				Number:   "XYZ-002",
				Provider: "AVBASE",
				Title:    "Community Title 2",
				Actors:   pq.StringArray{"Canonical Real Actress 2"},
				CoverURL: imgServer.URL + "/good.jpg",
				Homepage: "https://avbase.test/xyz-002",
			},
		},
	}

	pUncensored := &stubMovieProvider{
		name:     "1Pondo",
		priority: 5,
		baseURL:  uUnc,
		accept: func(id string) string {
			// Only accepts 6-digit-3-digit format.
			if strings.HasPrefix(id, "010123") {
				return id
			}
			return ""
		},
		movies: map[string]*model.MovieInfo{},
	}

	app, cfgPath := newFusionTestEngine(t, []*stubMovieProvider{pOfficial, pCommunity, pUncensored})

	// 1. Cold-start search for XYZ-001 (unknown prefix).
	results, err := app.SearchMovieFusion("XYZ-001", true)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, fusion.ProviderName, results[0].Provider)
	assert.Equal(t, "XYZ-001", results[0].ID)
	assert.Equal(t, pq.StringArray{"Canonical Real Actress"}, results[0].Actors)

	// 1Pondo was locally filtered out (0 HTTP/fetch calls).
	assert.Equal(t, 0, pUncensored.callCount)

	// Verify silent auto-learning persisted XYZ prefix to fusion.yaml!
	reloadedStore, err := fusion.NewStore(cfgPath)
	require.NoError(t, err)
	rule, ok := fusion.MatchRule(reloadedStore.Get(), fusion.ExtractRoutingKey("XYZ-002"))
	require.True(t, ok)
	assert.Equal(t, "XYZ", rule.Pattern)
	assert.Equal(t, fusion.OriginAuto, rule.Origin)
	assert.Equal(t, []string{"FANZA"}, rule.Official)
	assert.Equal(t, []string{"AVBASE"}, rule.Community)

	// 2. GetFusionMovieInfo hits DB cache and returns fused official summary + community actor.
	info, err := app.GetFusionMovieInfo("XYZ-001", true)
	require.NoError(t, err)
	assert.Equal(t, "Complete official plot summary from FANZA.", info.Summary)
	assert.Equal(t, pq.StringArray{"Canonical Real Actress"}, info.Actors)

	// 3. Image fallback on 404 (FANZA broken.jpg -> AVBASE good.jpg).
	img, err := app.GetFusionMovieBackdropImage("XYZ-001")
	require.NoError(t, err)
	require.NotNil(t, img)
	rec, err := app.getFusionRecordFromDB("XYZ-001")
	require.NoError(t, err)
	assert.Equal(t, imgServer.URL+"/good.jpg", rec.WorkingCoverURL)
	assert.Equal(t, "AVBASE", rec.WorkingCoverProvider)

	// 4. Second movie with same prefix XYZ-002 uses learned rule & tests placeholder image fallback!
	trace, err := app.DebugFusion(&fusion.DebugRequest{
		Query:       "XYZ-002",
		SkipCache:   true,
		ProbeImages: true,
	})
	require.NoError(t, err)
	assert.False(t, trace.UsedColdStartProbe)
	require.NotNil(t, trace.MatchedRule)
	assert.Equal(t, "XYZ", trace.MatchedRule.Pattern)
	assert.Equal(t, "Complete official plot summary from FANZA.", info.Summary)
	require.NotNil(t, trace.Merged)
	assert.Equal(t, imgServer.URL+"/good.jpg", trace.Merged.CoverURL)
	assert.Equal(t, "AVBASE", trace.FieldTraces["actors"].Winner)
	assert.Equal(t, "FANZA", trace.FieldTraces["summary"].Winner)

	// Verify image probe marked FANZA's white box as placeholder and selected AVBASE's good.jpg.
	var sawPlaceholder, sawSelected bool
	for _, pr := range trace.ImageProbes {
		if pr.Target == "cover" && pr.Provider == "FANZA" && pr.Status == "placeholder" {
			sawPlaceholder = true
		}
		if pr.Target == "cover" && pr.Provider == "AVBASE" && pr.Status == "ok" && pr.Selected {
			sawSelected = true
		}
	}
	assert.True(t, sawPlaceholder, "expected FANZA placeholder to be detected")
	assert.True(t, sawSelected, "expected AVBASE healthy image to be selected")
}

func TestFusionLuxuAliasAndProviderFormats(t *testing.T) {
	uMGS, _ := url.Parse("https://mgs.test")
	uBus, _ := url.Parse("https://javbus.test")

	// MGS only recognizes full "259LUXU-1843".
	pMGS := &stubMovieProvider{
		name:     "MGS",
		priority: 10,
		baseURL:  uMGS,
		movies: map[string]*model.MovieInfo{
			"259LUXU-1843": {
				ID:       "259LUXU-1843",
				Number:   "259LUXU-1843",
				Provider: "MGS",
				Title:    "ラグジュTV 1843",
				Summary:  "MGS official complete plot description for 259LUXU-1843.",
				Actors:   pq.StringArray{"素人假名A"},
				CoverURL: "https://mgs.test/259luxu-1843.jpg",
				Homepage: "https://mgs.test/product/259LUXU-1843",
			},
		},
	}

	// JavBus only recognizes short "LUXU-1843".
	pJavBus := &stubMovieProvider{
		name:     "JavBus",
		priority: 9,
		baseURL:  uBus,
		movies: map[string]*model.MovieInfo{
			"LUXU-1843": {
				ID:       "LUXU-1843",
				Number:   "LUXU-1843",
				Provider: "JavBus",
				Title:    "LUXU-1843",
				Summary:  "",
				Actors:   pq.StringArray{"真实艺名女优"},
				CoverURL: "https://javbus.test/luxu-1843.jpg",
				Homepage: "https://javbus.test/LUXU-1843",
			},
		},
	}

	app, _ := newFusionTestEngine(t, []*stubMovieProvider{pMGS, pJavBus})

	// User searches short form "LUXU-1843".
	trace, err := app.DebugFusion(&fusion.DebugRequest{
		Query:       "LUXU-1843",
		SkipCache:   true,
		ProbeImages: false,
	})
	require.NoError(t, err)

	// Canonical number is upgraded to full "259LUXU-1843".
	assert.Equal(t, "259LUXU-1843", trace.RoutingKey.CanonicalNumber)
	require.NotNil(t, trace.Merged)
	assert.Equal(t, "259LUXU-1843", trace.Merged.ID)
	assert.Equal(t, "259LUXU-1843", trace.Merged.Number)

	// Fused result gets MGS summary + JavBus real actress name!
	assert.Equal(t, "MGS official complete plot description for 259LUXU-1843.", trace.Merged.Summary)
	assert.Equal(t, pq.StringArray{"真实艺名女优"}, trace.Merged.Actors)

	// Each provider hit on its first preferred format (1 call each, zero wasted requests!).
	assert.Equal(t, 1, pMGS.callCount)
	assert.Equal(t, 1, pJavBus.callCount)

	var mgsQuery, busQuery string
	for _, pt := range trace.Providers {
		if pt.Provider == "MGS" {
			mgsQuery = pt.QueryUsed
		}
		if pt.Provider == "JavBus" {
			busQuery = pt.QueryUsed
		}
	}
	assert.Equal(t, "259LUXU-1843", mgsQuery)
	assert.Equal(t, "LUXU-1843", busQuery)
}
