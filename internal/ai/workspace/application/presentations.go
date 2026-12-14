package application

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
	errors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

const PresentationEngineRevision = "04e06cb397b7f146c6e3e4f62ccddc0b72c041d2"
const MaxPresentationBytes = 8 << 20

type PresentationService struct{ store ports.PresentationStore }

func NewPresentationService(s ports.PresentationStore) *PresentationService {
	return &PresentationService{s}
}
func (s *PresentationService) Presentations(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.PresentationSummary], error) {
	if e := personal(a); e != nil {
		return ports.Page[ports.PresentationSummary]{}, e
	}
	return s.store.Presentations(ctx, a, p)
}
func (s *PresentationService) Presentation(ctx context.Context, a domain.Actor, id string, rev int64) (ports.Presentation, error) {
	if e := personal(a); e != nil {
		return ports.Presentation{}, e
	}
	if e := contentID(id); e != nil {
		return ports.Presentation{}, e
	}
	if rev < 0 {
		return ports.Presentation{}, errors.ErrInvalidFieldValue
	}
	return s.store.Presentation(ctx, a, id, rev)
}
func (s *PresentationService) PresentationVersions(ctx context.Context, a domain.Actor, id string) ([]ports.PresentationSummary, error) {
	if e := personal(a); e != nil {
		return nil, e
	}
	if e := contentID(id); e != nil {
		return nil, e
	}
	return s.store.PresentationVersions(ctx, a, id)
}
func (s *PresentationService) SavePresentation(ctx context.Context, a domain.Actor, id string, in ports.PresentationWrite, m ports.Mutation) (ports.PresentationSummary, error) {
	var out ports.PresentationSummary
	if e := personal(a); e != nil {
		return out, e
	}
	if id != "" {
		if e := contentID(id); e != nil {
			return out, e
		}
	}
	c, e := ValidatePresentation(in.Document)
	if e != nil {
		return out, e
	}
	c.ID = id
	c.ExpectedRevision = m.ExpectedRevision
	key, e := PrepareMutation(a, "presentation:save:"+id, m, c, id != "")
	if e != nil {
		return out, e
	}
	return s.store.SavePresentation(ctx, a, c, key)
}

var externalPresentationResource = regexp.MustCompile(`(?i)(https?://|javascript:|url\b|expression|\\|<script)`)
var embeddedPresentationImage = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,[a-zA-Z0-9+/=\s]+$`)

func ValidatePresentation(raw string) (ports.PresentationCommand, error) {
	var out ports.PresentationCommand
	invalid := func(reason string) (ports.PresentationCommand, error) {
		return out, errors.NewValidationError("document", reason)
	}
	if len(raw) > MaxPresentationBytes || !utf8.ValidString(raw) {
		return invalid("project exceeds 8 MiB or is not UTF-8")
	}
	var d map[string]any
	if json.Unmarshal([]byte(raw), &d) != nil || d == nil {
		return invalid("invalid project JSON")
	}
	num := func(m map[string]any, k string) float64 {
		v, ok := m[k].(float64)
		if !ok {
			return math.NaN()
		}
		return v
	}
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return v }
	if str(d, "format") != "dai.presentation" || (num(d, "version") != 1 && num(d, "version") != 2) || str(d, "engineRevision") != PresentationEngineRevision {
		return invalid("unsupported project or engine version")
	}
	out.Title = strings.TrimSpace(str(d, "title"))
	if utf8.RuneCountInString(out.Title) < 1 || utf8.RuneCountInString(out.Title) > 120 {
		return invalid("title must contain 1 to 120 characters")
	}
	size, ratio := num(d, "viewportSize"), num(d, "viewportRatio")
	if math.IsNaN(size) || size < 320 || size > 2000 || math.IsNaN(ratio) || ratio < .4 || ratio > 1.5 {
		return invalid("invalid canvas")
	}
	theme, ok := d["theme"].(map[string]any)
	if !ok {
		return invalid("theme is required")
	}
	if _, ok = theme["themeColors"].([]any); !ok {
		return invalid("theme colors must be an array")
	}
	slides, ok := d["slides"].([]any)
	if !ok || len(slides) < 1 || len(slides) > 30 {
		return invalid("must contain 1 to 30 slides")
	}
	out.Pages = len(slides)
	ids := map[string]bool{}
	unique := func(m map[string]any) bool {
		id := str(m, "id")
		if len(id) < 1 || len(id) > 100 || ids[id] {
			return false
		}
		ids[id] = true
		return true
	}
	for _, value := range slides {
		slide, ok := value.(map[string]any)
		if !ok || !unique(slide) {
			return invalid("slide IDs must be unique")
		}
		if b, ok := slide["background"].(map[string]any); ok && str(b, "type") != "solid" {
			return invalid("only solid backgrounds are supported")
		}
		delete(slide, "notes")
		delete(slide, "animations")
		elements, ok := slide["elements"].([]any)
		if !ok || len(elements) > 100 {
			return invalid("invalid slide elements")
		}
		for _, v := range elements {
			el, ok := v.(map[string]any)
			if !ok || !unique(el) {
				return invalid("element IDs must be unique")
			}
			for _, k := range []string{"left", "top", "width", "height", "rotate"} {
				n := num(el, k)
				if math.IsNaN(n) || math.Abs(n) > 10000 || ((k == "width" || k == "height") && n <= 0) {
					return invalid("invalid element geometry")
				}
			}
			delete(el, "link")
			switch str(el, "type") {
			case "text":
				if !presentationHTML(str(el, "content")) {
					return invalid("unsupported rich text")
				}
			case "shape":
				p := str(el, "path")
				vb, ok := el["viewBox"].([]any)
				if len(p) < 1 || len(p) > 30000 || !ok || len(vb) != 2 {
					return invalid("invalid shape")
				}
				delete(el, "pattern")
				if t, ok := el["text"].(map[string]any); ok && !presentationHTML(str(t, "content")) {
					return invalid("unsupported shape text")
				}
			case "image":
				if !embeddedPresentationImage.MatchString(str(el, "src")) {
					return invalid("images must be embedded PNG, JPEG or WebP")
				}
			default:
				return invalid("only text, shape and image elements are supported")
			}
		}
	}
	if num(d, "version") == 2 {
		design, ok := d["design"].(map[string]any)
		if !ok || num(design, "version") != 1 {
			return invalid("v2 requires versioned design metadata")
		}
		out.StyleID = str(design, "styleId")
		if !ValidPresentationStyle(out.StyleID) && out.StyleID != "custom" {
			return invalid("unknown style")
		}
		supportedVersion := func(v string) bool { return v == "1.0.0" || v == "1.1.0" || v == "1.2.0" }
		if !supportedVersion(str(design, "styleVersion")) || !supportedVersion(str(design, "compilerVersion")) {
			return invalid("unsupported style version")
		}
		if creation, exists := design["creation"]; exists && !validPresentationCreation(creation, out.StyleID) {
			return invalid("invalid creation plan or style snapshot")
		}
		if rawLayouts, exists := design["layouts"]; exists {
			layouts, ok := rawLayouts.([]any)
			if !ok || len(layouts) > 30 {
				return invalid("invalid layout metadata")
			}
			for _, layout := range layouts {
				switch layout {
				case "image-cover", "type-cover", "focus", "list", "photo-notes", "columns", "timeline", "steps", "split", "matrix", "section", "closing",
					"editorial-feature", "editorial-atlas", "editorial-gallery", "editorial-route", "editorial-index", "editorial-dialogue", "editorial-chapter", "editorial-manifesto":
				default:
					return invalid("unknown layout")
				}
			}
		}

		bindings, ok := design["bindings"].([]any)
		if !ok || len(bindings) > 3000 {
			return invalid("invalid content bindings")
		}
		bound := map[string]bool{}
		for _, rawBinding := range bindings {
			b, ok := rawBinding.(map[string]any)
			if !ok {
				return invalid("invalid binding")
			}
			id := str(b, "elementId")
			slideID := str(b, "slideId")
			page := num(b, "page")
			slot := str(b, "slot")
			if id == "" || len(id) > 100 || bound[id] || slideID == "" || len(slideID) > 100 || math.IsNaN(page) || page < 0 || page > 29 || math.Trunc(page) != page || (slot != "title" && slot != "body" && slot != "pointTitle" && slot != "pointBody") {
				return invalid("invalid binding reference")
			}
			bound[id] = true
			geometry, ok := b["geometry"].([]any)
			if !ok || len(geometry) != 4 {
				return invalid("invalid binding geometry")
			}
			for _, v := range geometry {
				if n, ok := v.(float64); !ok || math.IsNaN(n) || math.IsInf(n, 0) {
					return invalid("invalid binding geometry")
				}
			}
			if _, exists := b["point"]; exists {
				n := num(b, "point")
				if math.IsNaN(n) || n < 0 || n > 3 || math.Trunc(n) != n {
					return invalid("invalid binding point")
				}
			}
		}
		if rawPlan, exists := design["plan"]; exists {
			plan, ok := rawPlan.(map[string]any)
			if !ok {
				return invalid("invalid content plan")
			}
			pages, ok := plan["pages"].([]any)
			if !ok || len(pages) > 30 || len(str(plan, "title")) > 480 {
				return invalid("invalid content plan")
			}
			for _, rawPage := range pages {
				page, ok := rawPage.(map[string]any)
				if !ok {
					return invalid("invalid content page")
				}
				kind := str(page, "kind")
				if kind != "cover" && kind != "section" && kind != "statement" && kind != "columns" && kind != "process" && kind != "comparison" && kind != "closing" {
					return invalid("invalid page kind")
				}
				for _, k := range []string{"title", "body"} {
					text, ok := page[k].(string)
					if !ok || utf8.RuneCountInString(text) > 20000 {
						return invalid("invalid page text")
					}
				}
				points, ok := page["points"].([]any)
				if !ok || len(points) > 4 {
					return invalid("invalid points")
				}
				for _, v := range points {
					pt, ok := v.(map[string]any)
					if !ok {
						return invalid("invalid point")
					}
					for _, k := range []string{"title", "body"} {
						text, ok := pt[k].(string)
						if !ok || utf8.RuneCountInString(text) > 20000 {
							return invalid("invalid point text")
						}
					}
				}
			}
		}
	}
	normalized, _ := json.Marshal(d)
	// Reject active external resources throughout optional upstream properties.
	if presentationExternalResource(d, "") {
		return invalid("external resources and active content are not supported")
	}
	out.Document = string(normalized)
	return out, nil
}
func presentationHTML(raw string) bool {
	if len(raw) > 20000 {
		return false
	}
	nodes, e := html.ParseFragment(strings.NewReader(raw), nil)
	if e != nil {
		return false
	}
	tags := map[string]bool{"html": true, "head": true, "body": true, "p": true, "span": true, "strong": true, "em": true, "u": true, "s": true, "br": true, "ul": true, "ol": true, "li": true, "sup": true, "sub": true}
	properties := map[string]bool{"font-size": true, "font-family": true, "font-weight": true, "font-style": true, "text-decoration": true, "text-align": true, "color": true, "line-height": true, "letter-spacing": true}
	var visit func(*html.Node) bool
	visit = func(n *html.Node) bool {
		if n.Type == html.ElementNode && !tags[n.Data] {
			return false
		}
		for _, a := range n.Attr {
			if a.Key != "style" || externalPresentationResource.MatchString(a.Val) {
				return false
			}
			for _, decl := range strings.Split(a.Val, ";") {
				if strings.TrimSpace(decl) == "" {
					continue
				}
				pair := strings.SplitN(decl, ":", 2)
				if len(pair) != 2 || !properties[strings.TrimSpace(strings.ToLower(pair[0]))] || strings.ContainsAny(pair[1], `\<>`) {
					return false
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if !visit(c) {
				return false
			}
		}
		return true
	}
	for _, n := range nodes {
		if !visit(n) {
			return false
		}
	}
	return true
}
func ValidPresentationStyle(s string) bool {
	return s == "blueprint" || s == "editorial" || s == "business"
}

// PresentationText reads a single editable target from the canonical scene.
func PresentationText(raw, slideID, elementID string) (string, error) {
	var d struct {
		Slides []struct {
			ID       string `json:"id"`
			Elements []struct {
				ID      string `json:"id"`
				Type    string `json:"type"`
				Content string `json:"content"`
				Lock    bool   `json:"lock"`
			} `json:"elements"`
		} `json:"slides"`
	}
	if json.Unmarshal([]byte(raw), &d) != nil {
		return "", errors.ErrInvalidFieldValue
	}
	for _, s := range d.Slides {
		if s.ID != slideID {
			continue
		}
		for _, el := range s.Elements {
			if el.ID != elementID || el.Type != "text" || el.Lock {
				continue
			}
			nodes, e := html.ParseFragment(strings.NewReader(el.Content), nil)
			if e != nil {
				return "", e
			}
			var b strings.Builder
			var walk func(*html.Node)
			walk = func(n *html.Node) {
				if n.Type == html.TextNode {
					b.WriteString(n.Data)
				}
				if n.Type == html.ElementNode && n.Data == "br" {
					b.WriteByte('\n')
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				if n.Type == html.ElementNode && (n.Data == "p" || n.Data == "li") {
					b.WriteByte('\n')
				}
			}
			for _, n := range nodes {
				walk(n)
			}
			return strings.TrimRightFunc(regexp.MustCompile(`\n{3,}`).ReplaceAllString(b.String(), "\n\n"), unicode.IsSpace), nil
		}
	}
	return "", fmt.Errorf("%w: editable text not found", errors.ErrNotFound)
}

func presentationExternalResource(v any, key string) bool {
	switch key {
	case "content", "title", "name", "design":
		return false
	}
	switch value := v.(type) {
	case string:
		if key == "src" && embeddedPresentationImage.MatchString(value) {
			return false
		}
		return externalPresentationResource.MatchString(value)
	case map[string]any:
		for k, item := range value {
			if presentationExternalResource(item, k) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if presentationExternalResource(item, "") {
				return true
			}
		}
	}
	return false
}
