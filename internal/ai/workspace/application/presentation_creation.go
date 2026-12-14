package application

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

func creationString(m map[string]any, key string) string { value, _ := m[key].(string); return value }

var presentationMetaID = regexp.MustCompile(`^[a-zA-Z0-9:_-]{1,100}$`)
var presentationHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Planning and style snapshots travel with the document but are never evaluated
// as HTML, CSS or provider instructions. Existing documents may omit this block.
func validPresentationCreation(raw any, styleID string) bool {
	d, ok := raw.(map[string]any)
	if !ok || d["version"] != float64(1) || !boundedPresentationString(d["audience"], 200, false) || !boundedPresentationString(d["purpose"], 300, false) {
		return false
	}
	pages, ok := d["pages"].([]any)
	if !ok || len(pages) > 30 {
		return false
	}
	ids := map[string]bool{}
	for _, value := range pages {
		p, ok := value.(map[string]any)
		if !ok || !presentationMetaID.MatchString(creationString(p, "slideId")) || ids[creationString(p, "slideId")] || !boundedPresentationString(p["goal"], 300, false) || !boundedPresentationString(p["imageBrief"], 500, false) {
			return false
		}
		ids[creationString(p, "slideId")] = true
		if v := creationString(p, "visual"); v != "auto" && v != "text" && v != "artwork" {
			return false
		}
	}
	if preset, exists := d["preset"]; exists {
		p, ok := preset.(map[string]any)
		if !ok || !presentationMetaID.MatchString(creationString(p, "id")) || !boundedPresentationString(p["name"], 60, true) {
			return false
		}
		revision, ok := p["revision"].(map[string]any)
		if !ok || !presentationMetaID.MatchString(creationString(revision, "id")) || !boundedPresentationString(revision["name"], 40, true) {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, creationString(revision, "createdAt")); err != nil {
			return false
		}
		definition, ok := revision["definition"].(map[string]any)
		if !ok || creationString(definition, "baseStyleId") != styleID || !validPresentationStyleDefinition(definition) {
			return false
		}
	}
	return true
}

func boundedPresentationString(value any, max int, required bool) bool {
	s, ok := value.(string)
	return ok && utf8.RuneCountInString(s) <= max && (!required || strings.TrimSpace(s) != "")
}

func validPresentationStyleDefinition(d map[string]any) bool {
	style := creationString(d, "baseStyleId")
	if !ValidPresentationStyle(style) {
		return false
	}
	version := creationString(d, "baseVersion")
	if version != "1.0.0" && version != "1.1.0" && version != "1.2.0" {
		return false
	}
	if policy := creationString(d, "imagePolicy"); policy != "none" && policy != "artwork" {
		return false
	}
	colors, ok := d["colors"].(map[string]any)
	if !ok {
		return false
	}
	for _, name := range []string{"bg", "ink", "accent", "secondary", "soft", "line", "muted", "paper", "light"} {
		if !presentationHexColor.MatchString(creationString(colors, name)) {
			return false
		}
	}
	fonts, ok := d["fonts"].(map[string]any)
	if !ok {
		return false
	}
	for _, name := range []string{"body", "title", "number"} {
		font := creationString(fonts, name)
		if font != "PingFang SC" && font != "Songti SC" && font != "Menlo" {
			return false
		}
	}
	layouts, ok := d["layouts"].(map[string]any)
	if !ok || len(layouts) > 7 {
		return false
	}
	basic := map[string][]string{
		"cover": {"image-cover", "type-cover"}, "section": {"section", "type-cover"}, "statement": {"focus", "list"},
		"columns": {"photo-notes", "columns"}, "process": {"timeline", "steps"}, "comparison": {"split", "matrix"}, "closing": {"closing", "type-cover"},
	}
	editorial := map[string][]string{
		"section": {"editorial-chapter"}, "closing": {"editorial-chapter"}, "statement": {"editorial-feature", "editorial-manifesto"},
		"columns": {"editorial-atlas", "editorial-gallery"}, "process": {"editorial-route", "editorial-index"}, "comparison": {"editorial-dialogue"},
	}
	for kind, raw := range layouts {
		allowed, exists := basic[kind]
		if !exists {
			return false
		}
		if style == "editorial" {
			allowed = append(allowed, editorial[kind]...)
		}
		items, ok := raw.([]any)
		if !ok || len(items) > 10 {
			return false
		}
		for _, item := range items {
			found := false
			for _, candidate := range allowed {
				if item == candidate {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}
