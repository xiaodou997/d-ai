package application

import (
	"regexp"
	"strings"
	"unicode/utf8"

	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
var variable = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]{0,31})\s*\}\}`)

func ValidateAssistantDefinition(d ports.AssistantDefinition) error {
	for _, f := range []struct {
		name, value string
		max         int
		required    bool
	}{
		{"name", d.Name, 80, true}, {"description", d.Description, 500, false}, {"icon", d.Icon, 80, false},
		{"category", d.Category, 40, false}, {"instructions", d.Instructions, 16000, true},
		{"example_input", d.ExampleInput, 4000, false}, {"model_preference", d.ModelPreference, 120, false},
	} {
		if !utf8.ValidString(f.value) || utf8.RuneCountInString(f.value) > f.max || (f.required && strings.TrimSpace(f.value) == "") {
			return aierrors.NewValidationError(f.name, "invalid text length or encoding")
		}
	}
	if d.OutputMode != "chat" && d.OutputMode != "image_prompt" {
		return aierrors.NewValidationError("output_mode", "unsupported output mode")
	}
	if len(d.Inputs) > 20 {
		return aierrors.NewValidationError("inputs", "at most 20 fields are supported")
	}
	fields := map[string]ports.InputField{}
	for _, f := range d.Inputs {
		if !fieldName.MatchString(f.Name) || strings.TrimSpace(f.Label) == "" || utf8.RuneCountInString(f.Label) > 80 {
			return aierrors.NewValidationError("inputs", "invalid field name or label")
		}
		if _, ok := fields[f.Name]; ok {
			return aierrors.NewValidationError("inputs", "duplicate field name")
		}
		fields[f.Name] = f
		switch f.Type {
		case "short_text", "long_text":
			if len(f.Options) != 0 {
				return aierrors.NewValidationError("inputs", "text fields cannot have options")
			}
		case "select":
			if len(f.Options) < 2 || len(f.Options) > 20 {
				return aierrors.NewValidationError("inputs", "select requires 2 to 20 options")
			}
			seen := map[string]bool{}
			for _, option := range f.Options {
				if strings.TrimSpace(option) == "" || utf8.RuneCountInString(option) > 100 || seen[option] {
					return aierrors.NewValidationError("inputs", "invalid or duplicate option")
				}
				seen[option] = true
			}
		default:
			return aierrors.NewValidationError("inputs", "unsupported field type")
		}
	}
	for _, match := range variable.FindAllStringSubmatch(d.Instructions, -1) {
		if _, ok := fields[match[1]]; !ok {
			return aierrors.NewValidationError("instructions", "undefined input variable")
		}
	}
	remaining := variable.ReplaceAllString(d.Instructions, "")
	if strings.Contains(remaining, "{{") || strings.Contains(remaining, "}}") {
		return aierrors.NewValidationError("instructions", "only named input placeholders are supported")
	}
	return nil
}

func RenderAssistantPreview(d ports.AssistantDefinition, values map[string]string) (ports.AssistantPreview, error) {
	if err := ValidateAssistantDefinition(d); err != nil {
		return ports.AssistantPreview{}, err
	}
	known := map[string]bool{}
	for _, f := range d.Inputs {
		known[f.Name] = true
		value := values[f.Name]
		max := 12000
		if f.Type == "short_text" {
			max = 200
		}
		if !utf8.ValidString(value) || utf8.RuneCountInString(value) > max || (f.Required && strings.TrimSpace(value) == "") {
			return ports.AssistantPreview{}, aierrors.NewValidationError("values", "missing or oversized input")
		}
		if f.Type == "select" && value != "" {
			found := false
			for _, option := range f.Options {
				found = found || option == value
			}
			if !found {
				return ports.AssistantPreview{}, aierrors.NewValidationError("values", "invalid selected option")
			}
		}
	}
	for name := range values {
		if !known[name] {
			return ports.AssistantPreview{}, aierrors.NewValidationError("values", "unknown input field")
		}
	}
	instructions := variable.ReplaceAllStringFunc(d.Instructions, func(match string) string { return values[variable.FindStringSubmatch(match)[1]] })
	if utf8.RuneCountInString(instructions) > 64000 {
		return ports.AssistantPreview{}, aierrors.NewValidationError("values", "preview exceeds size limit")
	}
	return ports.AssistantPreview{Instructions: instructions, OutputMode: d.OutputMode}, nil
}
