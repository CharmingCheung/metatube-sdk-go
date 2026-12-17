package engine

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/metatube-community/metatube-sdk-go/common/number"
	R "github.com/metatube-community/metatube-sdk-go/constant"
	"github.com/metatube-community/metatube-sdk-go/detector"
	"github.com/metatube-community/metatube-sdk-go/fusion"
	"github.com/metatube-community/metatube-sdk-go/imageutil"
	"github.com/metatube-community/metatube-sdk-go/model"
	mt "github.com/metatube-community/metatube-sdk-go/provider"
)

const maxFusionImageBytes = 25 << 20 // 25 MiB

// GetFusionMoviePrimaryImage fetches the primary poster image for a fusion movie with multi-source fallback.
func (e *Engine) GetFusionMoviePrimaryImage(id string, ratio, pos float64) (image.Image, error) {
	img, movieNumber, err := e.fetchBestFusionImage(id, true)
	if err != nil {
		return nil, err
	}
	if ratio < 0 {
		ratio = R.PrimaryImageRatio
	}
	var auto bool
	if pos < 0 {
		pos = defaultMoviePrimaryImagePosition
		auto = number.RequiresFaceDetection(movieNumber)
	}
	if auto {
		if axisR, found := detector.FindPrimaryFaceAxisRatio(img, ratio, true); found {
			pos = axisR
		}
	}
	return imageutil.CropImagePosition(img, ratio, pos), nil
}

// GetFusionMovieThumbImage fetches the thumb image for a fusion movie with multi-source fallback.
func (e *Engine) GetFusionMovieThumbImage(id string) (image.Image, error) {
	img, _, err := e.fetchBestFusionImage(id, false)
	if err != nil {
		return nil, err
	}
	return imageutil.CropImagePosition(img, R.ThumbImageRatio, defaultMovieThumbImagePosition), nil
}

// GetFusionMovieBackdropImage fetches the backdrop image for a fusion movie with multi-source fallback.
func (e *Engine) GetFusionMovieBackdropImage(id string) (image.Image, error) {
	img, _, err := e.fetchBestFusionImage(id, false)
	if err != nil {
		return nil, err
	}
	return imageutil.CropImagePosition(img, R.BackdropImageRatio, defaultMovieBackdropImagePosition), nil
}

func (e *Engine) fetchBestFusionImage(id string, thumb bool) (image.Image, string, error) {
	if !e.IsFusionEnabled() {
		return nil, "", mt.ErrProviderNotFound
	}
	cfg := e.fusionStore.Get()
	rk, _, _ := fusion.ResolveRouting(cfg, fusion.ExtractRoutingKey(id))
	canonical := rk.CanonicalNumber
	if canonical == "" {
		return nil, "", mt.ErrInvalidID
	}

	rec, err := e.getFusionRecordFromDB(canonical)
	if err != nil || (len(rec.CoverCandidates) == 0 && len(rec.ThumbCandidates) == 0) {
		if _, gErr := e.GetFusionMovieInfo(canonical, false); gErr != nil {
			return nil, "", gErr
		}
		if rec, err = e.getFusionRecordFromDB(canonical); err != nil {
			return nil, "", err
		}
	}

	candidates := buildOrderedCandidates(rec, thumb)
	if len(candidates) == 0 {
		return nil, "", mt.ErrImageNotFound
	}

	imgCfg := e.fusionStore.Get().ImageFallback
	var fallbackImg image.Image
	var fallbackCand model.FusionImageCandidate
	var lastErr error

	for _, cand := range candidates {
		img, probe := e.fetchAndValidateImage(cand, imgCfg)
		if probe.Status == "ok" && img != nil {
			if (thumb && rec.WorkingThumbURL != cand.URL) || (!thumb && rec.WorkingCoverURL != cand.URL) {
				e.updateFusionWorkingImage(rec.ID, thumb, cand.Provider, cand.URL)
			}
			return img, rec.Number, nil
		}
		if img != nil && fallbackImg == nil {
			fallbackImg = img
			fallbackCand = cand
		}
		if probe.Error != "" {
			lastErr = fmt.Errorf("%s (%s): %s", cand.Provider, probe.Status, probe.Error)
		}
		if !imgCfg.Enabled && img != nil {
			return img, rec.Number, nil
		}
	}

	// If every candidate failed strict quality checks (e.g. small cover), return the first decodable one.
	if fallbackImg != nil {
		e.updateFusionWorkingImage(rec.ID, thumb, fallbackCand.Provider, fallbackCand.URL)
		return fallbackImg, rec.Number, nil
	}
	if lastErr != nil {
		return nil, "", lastErr
	}
	return nil, "", mt.ErrImageNotFound
}

func buildOrderedCandidates(rec *model.FusionRecord, thumb bool) []model.FusionImageCandidate {
	var base []model.FusionImageCandidate
	var workingURL, workingProv string
	if thumb {
		workingURL, workingProv = rec.WorkingThumbURL, rec.WorkingThumbProvider
		base = append(base, rec.ThumbCandidates...)
		base = append(base, rec.CoverCandidates...)
	} else {
		workingURL, workingProv = rec.WorkingCoverURL, rec.WorkingCoverProvider
		base = append(base, rec.CoverCandidates...)
		base = append(base, rec.ThumbCandidates...)
	}

	out := make([]model.FusionImageCandidate, 0, len(base)+1)
	seen := make(map[string]struct{}, len(base)+1)
	if workingURL != "" {
		out = append(out, model.FusionImageCandidate{
			Provider: workingProv,
			URL:      workingURL,
			Kind:     "cached_working",
		})
		seen[workingURL] = struct{}{}
	}
	for _, c := range base {
		if c.URL == "" {
			continue
		}
		if _, ok := seen[c.URL]; ok {
			continue
		}
		seen[c.URL] = struct{}{}
		out = append(out, c)
	}
	return out
}

func (e *Engine) probeImageCandidates(
	target string,
	candidates []model.FusionImageCandidate,
	imgCfg fusion.ImageFallbackConfig,
	onEach func(fusion.ImageProbeResult),
) ([]fusion.ImageProbeResult, *model.FusionImageCandidate) {
	results := make([]fusion.ImageProbeResult, 0, len(candidates))
	var selected *model.FusionImageCandidate

	for i := range candidates {
		cand := candidates[i]
		_, probe := e.fetchAndValidateImage(cand, imgCfg)
		probe.Target = target
		if selected == nil && probe.Status == "ok" {
			probe.Selected = true
			cp := cand
			selected = &cp
		}
		results = append(results, probe)
		if onEach != nil {
			onEach(probe)
		}
		// Once we have a confirmed healthy image and probed at least the top candidates, keep probing up to 5 so UI can inspect alternatives without being slow.
		if i >= 4 && selected != nil {
			break
		}
	}
	return results, selected
}

func (e *Engine) fetchAndValidateImage(cand model.FusionImageCandidate, imgCfg fusion.ImageFallbackConfig) (image.Image, fusion.ImageProbeResult) {
	started := time.Now()
	probe := fusion.ImageProbeResult{
		Kind:     cand.Kind,
		Provider: cand.Provider,
		URL:      cand.URL,
	}

	if imgCfg.DetectPlaceholder && isPlaceholderURL(cand.URL) {
		probe.Status = "placeholder"
		probe.Error = "URL 命中常见占位图特征"
		probe.DurationMs = time.Since(started).Milliseconds()
		return nil, probe
	}

	var provider mt.Provider
	if p, err := e.GetMovieProviderByName(cand.Provider); err == nil {
		provider = p
	}

	resp, err := e.Fetch(cand.URL, provider)
	if err != nil {
		probe.Status = "http_error"
		probe.Error = err.Error()
		probe.DurationMs = time.Since(started).Milliseconds()
		return nil, probe
	}
	defer resp.Body.Close()

	probe.HTTPStatus = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		probe.Status = "http_error"
		probe.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		probe.DurationMs = time.Since(started).Milliseconds()
		return nil, probe
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFusionImageBytes))
	if err != nil {
		probe.Status = "http_error"
		probe.Error = err.Error()
		probe.DurationMs = time.Since(started).Milliseconds()
		return nil, probe
	}
	probe.Bytes = len(data)

	img, _, err := imageutil.Decode(bytes.NewReader(data))
	if err != nil {
		probe.Status = "decode_error"
		probe.Error = err.Error()
		probe.DurationMs = time.Since(started).Milliseconds()
		return nil, probe
	}

	bounds := img.Bounds()
	probe.Width = bounds.Dx()
	probe.Height = bounds.Dy()

	if imgCfg.Enabled {
		if probe.Bytes < imgCfg.MinBytes || probe.Width < imgCfg.MinWidth || probe.Height < imgCfg.MinHeight {
			probe.Status = "too_small"
			probe.Error = fmt.Sprintf("图片尺寸或体积过小 (%dx%d, %d bytes)", probe.Width, probe.Height, probe.Bytes)
			probe.DurationMs = time.Since(started).Milliseconds()
			return img, probe
		}
		if imgCfg.DetectPlaceholder && isPlaceholderImage(img) {
			probe.Status = "placeholder"
			probe.Error = "疑似空白或 NOW PRINTING 占位图"
			probe.DurationMs = time.Since(started).Milliseconds()
			return img, probe
		}
	}

	probe.Status = "ok"
	probe.DurationMs = time.Since(started).Milliseconds()
	return img, probe
}

func isPlaceholderURL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	for _, token := range []string{
		"now_printing",
		"nowprinting",
		"noimage",
		"no_image",
		"no-image",
		"nopicture",
		"comingsoon",
		"coming_soon",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// isPlaceholderImage detects blank/solid images and monochrome "NOW PRINTING" banner cards.
func isPlaceholderImage(img image.Image) bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return true
	}

	const grid = 24
	stepX := max(1, w/grid)
	stepY := max(1, h/grid)

	var (
		count      int
		sumLum     float64
		sumLumSq   float64
		sumChroma  float64
		nearWhite  int
		nearGray   int
		firstR     uint8
		firstG     uint8
		firstB     uint8
		sameAsEdge int
	)

	// Reference top-left pixel as background color.
	r0, g0, b0, _ := img.At(b.Min.X, b.Min.Y).RGBA()
	firstR, firstG, firstB = uint8(r0>>8), uint8(g0>>8), uint8(b0>>8)

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			rr, gg, bb, _ := img.At(x, y).RGBA()
			r, g, bl := float64(rr>>8), float64(gg>>8), float64(bb>>8)
			lum := 0.299*r + 0.587*g + 0.114*bl
			sumLum += lum
			sumLumSq += lum * lum

			maxC := math.Max(r, math.Max(g, bl))
			minC := math.Min(r, math.Min(g, bl))
			chroma := maxC - minC
			sumChroma += chroma

			if lum > 240 && chroma < 12 {
				nearWhite++
			}
			if chroma < 10 {
				nearGray++
			}
			if absDiffU8(uint8(rr>>8), firstR) <= 10 &&
				absDiffU8(uint8(gg>>8), firstG) <= 10 &&
				absDiffU8(uint8(bb>>8), firstB) <= 10 {
				sameAsEdge++
			}
			count++
		}
	}
	if count == 0 {
		return true
	}

	meanLum := sumLum / float64(count)
	variance := (sumLumSq / float64(count)) - meanLum*meanLum
	if variance < 0 {
		variance = 0
	}
	stdLum := math.Sqrt(variance)
	meanChroma := sumChroma / float64(count)
	edgeRatio := float64(sameAsEdge) / float64(count)
	grayRatio := float64(nearGray) / float64(count)
	whiteRatio := float64(nearWhite) / float64(count)

	// 1. Nearly solid-color image (blank / broken fill).
	if stdLum < 6.0 {
		return true
	}
	// 2. Monochrome card with >= 86% uniform background (e.g. DMM "NOW PRINTING" white/gray box).
	if meanChroma < 8.0 && grayRatio > 0.90 && (edgeRatio > 0.84 || whiteRatio > 0.84) {
		return true
	}
	return false
}

func absDiffU8(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}
