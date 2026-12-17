package route

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/database"
	"github.com/metatube-community/metatube-sdk-go/engine"
	"github.com/metatube-community/metatube-sdk-go/route/auth"
)

func TestFusionRoutesAndAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(&database.Config{DSN: "", DisableAutomaticPing: true})
	require.NoError(t, err)

	cfgPath := filepath.Join(t.TempDir(), "fusion.yaml")
	app := engine.New(db, engine.WithFusionConfigPath(cfgPath))
	require.NoError(t, app.DBAutoMigrate(true))

	r := New(app, auth.Token("secret-token"))

	// 1. Auth status is public and reports auth_required=true.
	req := httptest.NewRequest(http.MethodGet, "/v1/fusion/auth-status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"auth_required":true`)

	// 2. Management API rejects missing token.
	req = httptest.NewRequest(http.MethodGet, "/v1/fusion/config", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// 3. Management API succeeds with valid Bearer token.
	req = httptest.NewRequest(http.MethodGet, "/v1/fusion/config", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"persisted":true`)

	// 4. Upsert and delete a routing rule.
	ruleBody, _ := json.Marshal(map[string]any{
		"pattern":    "SONE",
		"match_type": "prefix",
		"locked":     true,
		"official":   []string{"FANZA"},
		"community":  []string{"AVBASE", "JAVBus"},
		"note":       "S1 new prefix",
	})
	req = httptest.NewRequest(http.MethodPut, "/v1/fusion/rules", bytes.NewReader(ruleBody))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"pattern":"SONE"`)

	// 5. Embedded /ui/ serves HTML without requiring Authorization header.
	req = httptest.NewRequest(http.MethodGet, "/ui/", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "MetaTube Fusion Studio")

	// 6. SSE streaming debug endpoint returns incremental event stream.
	streamBody, _ := json.Marshal(map[string]any{
		"query":        "NONEXISTENT-99999",
		"skip_cache":   true,
		"probe_images": false,
		"draft_config": map[string]any{
			"version": 1,
			"enabled": true,
			"groups": map[string]any{
				"disabled": []string{},
			},
			"rules": []map[string]any{
				{
					"id":         "test-empty",
					"pattern":    "NONEXISTENT",
					"match_type": "prefix",
					"origin":     "manual",
					"official":   []string{},
					"community":  []string{},
				},
			},
		},
	})
	req = httptest.NewRequest(http.MethodPost, "/v1/fusion/debug/stream", bytes.NewReader(streamBody))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "text/event-stream")
	assert.Contains(t, w.Body.String(), "event: start")
	assert.Contains(t, w.Body.String(), "event: routing")
	assert.Contains(t, w.Body.String(), "event: complete")
}
