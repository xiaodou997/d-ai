package domain

// CodexModelLimits describes the capabilities common to all eligible routes.
// A zero window is unknown and is omitted from the client catalog.
type CodexModelLimits struct {
	UltraFast     bool // A selectable tier if any eligible route offers it.
	ContextWindow int64
	ImageInput    bool
}

func (a CodexModelLimits) Intersect(b CodexModelLimits) CodexModelLimits {
	return CodexModelLimits{UltraFast: a.UltraFast || b.UltraFast, ContextWindow: min(a.ContextWindow, b.ContextWindow), ImageInput: a.ImageInput && b.ImageInput}
}

// Complete is false while one or more account manifests are unknown. Such
// accounts cannot confirm image/context capabilities, but another verified
// account can still offer Ultra Fast as a separately selected route.
type CodexPoolSnapshot struct {
	Models   map[string]CodexModelLimits
	Complete bool
}

type CodexCatalogEntry struct {
	Slug   string
	Limits CodexModelLimits
}

// CodexBindingPolicy is an optional operator declaration on one model binding.
type CodexBindingPolicy struct {
	ContextWindow int64  `json:"context_window,omitempty"`
	ImageInput    string `json:"image_input,omitempty"`
}

func (p CodexBindingPolicy) Apply(limits CodexModelLimits) CodexModelLimits {
	if p.ContextWindow > 0 {
		limits.ContextWindow = p.ContextWindow
	}
	switch p.ImageInput {
	case "text_image":
		limits.ImageInput = true
	case "text":
		limits.ImageInput = false
	}
	return limits
}
