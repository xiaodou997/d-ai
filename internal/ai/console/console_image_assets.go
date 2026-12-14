package console

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"xiaodou/dai/internal/ai/imageassets"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type consoleImageTaskAssetDTO struct {
	ID                  string `json:"id,omitempty"`
	Index               int    `json:"index,omitempty"`
	PreviewURL          string `json:"preview_url,omitempty"`
	DisplayURL          string `json:"display_url"`
	OriginalURL         string `json:"original_url,omitempty"`
	OriginalContentType string `json:"content_type,omitempty"`
	OriginalSizeBytes   int64  `json:"size_bytes,omitempty"`
	PreviewContentType  string `json:"preview_content_type,omitempty"`
	PreviewSizeBytes    int64  `json:"preview_size_bytes,omitempty"`
	Width               int    `json:"width,omitempty"`
	Height              int    `json:"height,omitempty"`
	ExpiresAt           int64  `json:"expires_at,omitempty"`
}

func (s *Console) handleConsoleImageTaskAsset(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if s.assetLibrary == nil {
		writeErr(w, 503, BizErrInternal, "asset library is unavailable")
		return
	}
	actor, err := assistantActor(*subject)
	if err != nil {
		writeConsoleImageTaskErr(w, assistantTaskError(err))
		return
	}
	index, err := strconv.Atoi(chi.URLParam(r, "index"))
	if err != nil {
		writeErr(w, 404, BizErrNotFound, "not found")
		return
	}
	content, err := s.assetLibrary.TaskImage(r.Context(), actor, chi.URLParam(r, "taskID"), index, chi.URLParam(r, "variant"))
	if err != nil {
		writeConsoleImageTaskErr(w, assistantTaskError(err))
		return
	}
	if content.Version != "" {
		w.Header().Set("ETag", strconv.Quote(content.Version))
	}
	w.Header().Set("Content-Type", content.ContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if chi.URLParam(r, "variant") == "original" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": content.Name}))
	}
	_, _ = w.Write(content.Data)
}

func (s *Console) handlePreviewVersions(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if s.assetLibrary == nil {
		writeErr(w, 503, BizErrInternal, "asset library is unavailable")
		return
	}
	actor, err := assistantActor(*subject)
	if err != nil {
		writeConsoleImageTaskErr(w, assistantTaskError(err))
		return
	}
	var input struct {
		Items []ports.TaskImageRef `json:"items"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !decodeAdminJSON(w, r, &input) {
		return
	}
	versions, err := s.assetLibrary.PreviewVersions(r.Context(), actor, input.Items)
	if err != nil {
		writeConsoleImageTaskErr(w, assistantTaskError(err))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeOK(w, versions)
}

func (s *Console) handleConsoleImageEphemeralAsset(w http.ResponseWriter, r *http.Request) {
	if s.imageAssets == nil {
		writeErr(w, http.StatusServiceUnavailable, BizErrInternal, "image asset service is not configured")
		return
	}
	assetID := strings.TrimSpace(chi.URLParam(r, "assetID"))
	if s.assetLibrary != nil {
		private, err := s.assetLibrary.PrivateEphemeral(r.Context(), assetID)
		if err != nil || private {
			writeErr(w, 404, BizErrNotFound, "not found")
			return
		}
	}
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	asset, err := s.imageAssets.EphemeralAsset(assetID, key)
	if err != nil {
		writeErr(w, http.StatusNotFound, BizErrNotFound, "not found")
		return
	}
	file, err := os.Open(asset.Path)
	if err != nil {
		writeErr(w, http.StatusNotFound, BizErrNotFound, "not found")
		return
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, BizErrInternal, "read image asset failed")
		return
	}
	w.Header().Set("Content-Type", asset.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(asset.Path), stat.ModTime(), file)
}

func consoleStoredImageAssetsToDTO(stored []imageassets.StoredAsset) []consoleImageTaskAssetDTO {
	if len(stored) == 0 {
		return nil
	}
	assets := make([]consoleImageTaskAssetDTO, 0, len(stored))
	for _, asset := range stored {
		assets = append(assets, consoleImageTaskAssetDTO{
			ID:                  asset.ID,
			Index:               asset.Index,
			PreviewURL:          asset.PreviewURL,
			DisplayURL:          asset.DisplayURL,
			OriginalURL:         asset.OriginalURL,
			OriginalContentType: asset.OriginalContentType,
			OriginalSizeBytes:   asset.OriginalSizeBytes,
			PreviewContentType:  asset.PreviewContentType,
			PreviewSizeBytes:    asset.PreviewSizeBytes,
			Width:               asset.Width,
			Height:              asset.Height,
			ExpiresAt:           asset.ExpiresAt.UnixMilli(),
		})
	}
	return assets
}

func extractConsoleImageTaskAssets(raw []byte) []consoleImageTaskAssetDTO {
	if len(raw) == 0 {
		return nil
	}
	var payload struct {
		Assets []consoleImageTaskAssetDTO `json:"assets"`
		Data   []struct {
			AssetRef    string `json:"asset_ref"`
			PreviewURL  string `json:"preview_url"`
			DisplayURL  string `json:"display_url"`
			URL         string `json:"url"`
			OriginalURL string `json:"original_url"`
			ExpiresAt   string `json:"expires_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	if len(payload.Assets) > 0 {
		return sanitizeConsoleImageTaskAssets(payload.Assets)
	}
	assets := make([]consoleImageTaskAssetDTO, 0, len(payload.Data))
	for index, item := range payload.Data {
		previewURL, displayURL, originalURL := imageassets.NormalizeAssetURLs(
			item.PreviewURL,
			firstNonEmptyImageURL(item.DisplayURL, item.URL),
			item.OriginalURL,
		)
		if previewURL == "" && displayURL == "" && originalURL == "" {
			continue
		}
		asset := consoleImageTaskAssetDTO{
			ID:          item.AssetRef,
			Index:       index,
			PreviewURL:  previewURL,
			DisplayURL:  displayURL,
			OriginalURL: originalURL,
		}
		if expiresAt, err := time.Parse(time.RFC3339, item.ExpiresAt); err == nil {
			asset.ExpiresAt = expiresAt.UnixMilli()
		}
		assets = append(assets, asset)
	}
	return assets
}

func sanitizeConsoleImageTaskAssets(items []consoleImageTaskAssetDTO) []consoleImageTaskAssetDTO {
	if len(items) == 0 {
		return nil
	}
	out := make([]consoleImageTaskAssetDTO, 0, len(items))
	for _, item := range items {
		item.PreviewURL, item.DisplayURL, item.OriginalURL = imageassets.NormalizeAssetURLs(
			item.PreviewURL,
			item.DisplayURL,
			item.OriginalURL,
		)
		if item.PreviewURL == "" && item.DisplayURL == "" && item.OriginalURL == "" {
			continue
		}
		out = append(out, item)
	}
	return out
}

func firstNonEmptyImageURL(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func setPrivateImageAssetURLs(taskID string, assets []consoleImageTaskAssetDTO) {
	for i := range assets {
		assets[i].PreviewURL = fmt.Sprintf("/runtime/v1/images/tasks/%s/assets/%d/preview", taskID, i)
		assets[i].DisplayURL = assets[i].PreviewURL
		assets[i].OriginalURL = fmt.Sprintf("/runtime/v1/images/tasks/%s/assets/%d/original", taskID, i)
	}
}
