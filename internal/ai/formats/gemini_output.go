package formats

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"xiaodou/dai/internal/ai/imagepayload"
)

// GeminiOutputImage is a final image part, not a request attachment. Remote
// references may be forwarded natively, but are not evidence of delivered bytes.
type GeminiOutputImage struct {
	MIME    string
	Data    string
	FileURI string
}

func GeminiFinalImage(part map[string]any) (GeminiOutputImage, bool) {
	if part["thought"] == true {
		return GeminiOutputImage{}, false
	}
	if inline, ok := nestedObject(part, "inlineData", "inline_data"); ok {
		kind := imageMIME(inline)
		data, _ := inline["data"].(string)
		if kind != "" && strings.TrimSpace(data) != "" {
			return GeminiOutputImage{MIME: kind, Data: data}, true
		}
	}
	file, ok := nestedObject(part, "fileData", "file_data")
	if !ok {
		return GeminiOutputImage{}, false
	}
	kind := imageMIME(file)
	if kind == "" {
		return GeminiOutputImage{}, false
	}
	uri, _ := file["fileUri"].(string)
	if uri == "" {
		uri, _ = file["file_uri"].(string)
	}
	uri = strings.TrimSpace(uri)
	if strings.HasPrefix(uri, "data:") {
		// Only embedded bytes can be verified locally. Never fetch a provider URL.
		bytes, _, _, err := imagepayload.DecodeInlineImageValue(uri)
		if err == nil && http.DetectContentType(bytes) == kind {
			return GeminiOutputImage{MIME: kind, Data: base64.StdEncoding.EncodeToString(bytes)}, true
		}
		return GeminiOutputImage{}, false
	}
	u, err := url.Parse(uri)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "gs") {
		return GeminiOutputImage{}, false
	}
	return GeminiOutputImage{MIME: kind, FileURI: uri}, true
}

func imageMIME(obj map[string]any) string {
	mt, _ := obj["mimeType"].(string)
	if mt == "" {
		mt, _ = obj["mime_type"].(string)
	}
	mt, _, _ = strings.Cut(mt, ";")
	mt = strings.ToLower(strings.TrimSpace(mt))
	if !strings.HasPrefix(mt, "image/") || len(mt) == len("image/") {
		return ""
	}
	return mt
}

// Count each candidate independently. A vector and its raster preview share
// one output. Do not charge on the strength of a URI, thought, or polling URL.
func GeminiFinalImageCount(candidates []any) int {
	total := 0
	for _, v := range candidates {
		c, _ := v.(map[string]any)
		content, _ := c["content"].(map[string]any)
		parts, _ := content["parts"].([]any)
		seen := make(map[string]bool)
		vector, raster := 0, 0
		for _, p := range parts {
			part, _ := p.(map[string]any)
			image, ok := GeminiFinalImage(part)
			if !ok || image.Data == "" || seen[image.Data] {
				continue
			}
			seen[image.Data] = true
			if image.MIME == "image/svg+xml" {
				vector++
			} else {
				raster++
			}
		}
		total += max(vector, raster)
	}
	return total
}
