package application

import (
	"testing"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestAssistantDefinitionRejectsExecutableOrUnknownPlaceholders(t *testing.T) {
	base := ports.AssistantDefinition{Name: "test", Instructions: "{{topic}}", Inputs: []ports.InputField{{Name: "topic", Label: "主题", Type: "short_text", Required: true}}, OutputMode: "chat"}
	if err := ValidateAssistantDefinition(base); err != nil {
		t.Fatal(err)
	}
	for _, template := range []string{"{{unknown}}", "{{topic | exec}}", "{{topic", "{{.Secrets}}", "{{topic()}}", "{{topic}} }}"} {
		d := base
		d.Instructions = template
		if err := ValidateAssistantDefinition(d); err == nil {
			t.Fatalf("accepted unsupported syntax %q", template)
		}
	}
	if _, err := RenderAssistantPreview(base, map[string]string{}); err == nil {
		t.Fatal("required input missing")
	}
	if _, err := RenderAssistantPreview(base, map[string]string{"topic": "ok", "secret": "no"}); err == nil {
		t.Fatal("unknown input accepted")
	}
	base.Inputs = append(base.Inputs, base.Inputs[0])
	if err := ValidateAssistantDefinition(base); err == nil {
		t.Fatal("duplicate field accepted")
	}
}
