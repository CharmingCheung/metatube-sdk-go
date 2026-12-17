package route

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/metatube-community/metatube-sdk-go/engine"
	"github.com/metatube-community/metatube-sdk-go/fusion"
	"github.com/metatube-community/metatube-sdk-go/route/auth"
	"github.com/metatube-community/metatube-sdk-go/webui"
)

func registerFusionRoutes(r *gin.Engine, system, private *gin.RouterGroup, app *engine.Engine, v auth.Validator) {
	// Unauthenticated endpoint so WebUI can check whether a Bearer token is required.
	system.GET("/fusion/auth-status", func(c *gin.Context) {
		c.JSON(http.StatusOK, &responseMessage{
			Data: gin.H{
				"auth_required": v != nil,
			},
		})
	})

	f := private.Group("/fusion", cacheNoStore())
	{
		f.GET("/config", getFusionConfig(app))
		f.PUT("/config", putFusionConfig(app))
		f.POST("/config/reload", reloadFusionConfig(app))

		f.GET("/rules", listFusionRules(app))
		f.PUT("/rules", upsertFusionRule(app))
		f.DELETE("/rules/:id", deleteFusionRule(app))

		f.POST("/debug", debugFusion(app))
		f.POST("/debug/stream", debugFusionStream(app))
		f.POST("/debug/apply-rule", applyDebugRule(app))
	}

	mountWebUI(r)
}

func getFusionConfig(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		store := app.FusionStore()
		c.JSON(http.StatusOK, &responseMessage{
			Data: gin.H{
				"config":      store.Get(),
				"config_path": store.Path(),
				"persisted":   store.Persisted(),
				"providers":   app.ListMovieProviderMetas(),
			},
		})
	}
}

func putFusionConfig(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		var next fusion.Config
		if err := c.ShouldBindJSON(&next); err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		saved, err := app.FusionStore().Replace(&next)
		if err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		c.JSON(http.StatusOK, &responseMessage{
			Data: gin.H{
				"config":      saved,
				"config_path": app.FusionStore().Path(),
				"persisted":   app.FusionStore().Persisted(),
				"providers":   app.ListMovieProviderMetas(),
			},
		})
	}
}

func reloadFusionConfig(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := app.FusionStore().Reload(); err != nil {
			abortWithStatusMessage(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, &responseMessage{
			Data: gin.H{
				"config":      app.FusionStore().Get(),
				"config_path": app.FusionStore().Path(),
				"persisted":   app.FusionStore().Persisted(),
				"providers":   app.ListMovieProviderMetas(),
			},
		})
	}
}

func listFusionRules(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, &responseMessage{
			Data: app.FusionStore().Get().Rules,
		})
	}
}

func upsertFusionRule(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rule fusion.RoutingRule
		if err := c.ShouldBindJSON(&rule); err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		if rule.Origin == "" {
			rule.Origin = fusion.OriginManual
		}
		saved, err := app.FusionStore().UpsertRule(rule)
		if err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		c.JSON(http.StatusOK, &responseMessage{Data: saved})
	}
}

func deleteFusionRule(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := app.FusionStore().DeleteRule(id); err != nil {
			abortWithStatusMessage(c, http.StatusNotFound, err)
			return
		}
		c.JSON(http.StatusOK, &responseMessage{Data: gin.H{"deleted": id}})
	}
}

func debugFusion(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req fusion.DebugRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		trace, err := app.DebugFusion(&req)
		if err != nil {
			abortWithError(c, err)
			return
		}
		c.JSON(http.StatusOK, &responseMessage{Data: trace})
	}
}

func debugFusionStream(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req fusion.DebugRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}

		c.Header("Content-Type", "text/event-stream; charset=utf-8")
		c.Header("Cache-Control", "no-cache, no-transform")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)

		flusher, _ := c.Writer.(http.Flusher)
		var writeMu sync.Mutex
		sendSSE := func(event string, payload any) {
			writeMu.Lock()
			defer writeMu.Unlock()
			if c.Request.Context().Err() != nil {
				return
			}
			data, err := json.Marshal(payload)
			if err != nil {
				return
			}
			_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data)
			if flusher != nil {
				flusher.Flush()
			}
		}

		_, err := app.DebugFusionStream(&req, func(ev fusion.ProgressEvent) {
			sendSSE(ev.Type, ev)
		})
		if err != nil {
			sendSSE("error", gin.H{"message": err.Error()})
		}
	}
}

type applyDebugRuleRequest struct {
	Pattern         string                      `json:"pattern" binding:"required"`
	MatchType       string                      `json:"match_type"`
	Aliases         []string                    `json:"aliases,omitempty"`
	ProviderFormats map[string]string           `json:"provider_formats,omitempty"`
	Official        []string                    `json:"official"`
	Community       []string                    `json:"community"`
	Locked          bool                        `json:"locked"`
	Note            string                      `json:"note"`
	SampleNumber    string                      `json:"sample_number"`
	FieldOverrides  map[string]fusion.FieldRule `json:"field_overrides,omitempty"`
}

func applyDebugRule(app *engine.Engine) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req applyDebugRuleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		var samples []string
		if s := strings.TrimSpace(req.SampleNumber); s != "" {
			samples = []string{s}
		}
		rule := fusion.RoutingRule{
			Pattern:         req.Pattern,
			MatchType:       req.MatchType,
			Aliases:         req.Aliases,
			ProviderFormats: req.ProviderFormats,
			Origin:          fusion.OriginManual,
			Locked:          req.Locked,
			Official:        req.Official,
			Community:       req.Community,
			FieldOverrides:  req.FieldOverrides,
			Note:            req.Note,
			SampleNumbers:   samples,
		}
		saved, err := app.FusionStore().UpsertRule(rule)
		if err != nil {
			abortWithStatusMessage(c, http.StatusBadRequest, err)
			return
		}
		c.JSON(http.StatusOK, &responseMessage{Data: saved})
	}
}

func mountWebUI(r *gin.Engine) {
	dist, err := webui.DistFS()
	if err != nil {
		return
	}

	serveFile := func(c *gin.Context, relPath string) bool {
		clean := strings.TrimPrefix(path.Clean("/"+relPath), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		f, err := dist.Open(clean)
		if err != nil {
			return false
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			return false
		}
		data, err := io.ReadAll(f)
		if err != nil {
			return false
		}
		ct := mime.TypeByExtension(path.Ext(clean))
		if ct == "" {
			ct = http.DetectContentType(data)
		}
		if strings.HasPrefix(clean, "assets/") {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			c.Header("Cache-Control", "no-store")
		}
		c.Data(http.StatusOK, ct, data)
		return true
	}

	r.GET("/ui", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/ui/")
	})
	r.GET("/ui/*filepath", func(c *gin.Context) {
		fp := strings.TrimPrefix(c.Param("filepath"), "/")
		if fp != "" && serveFile(c, fp) {
			return
		}
		if !serveFile(c, "index.html") {
			abortWithStatusMessage(c, http.StatusNotFound, "WebUI assets not found")
		}
	})
}
