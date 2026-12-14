package imageassets

import (
	"strings"
	"testing"
)

func TestPrivateTaskPayloadRemovesLegacyCapabilitiesFromAllRepresentations(t *testing.T) {
	raw := []byte(`{"data":[{"url":"https://old.test?key=secret","b64_json":"private"}],"assets":[{"original_url":"https://old.test?key=secret"}],"items":[{"url":"https://old.test?key=secret"}]}`)
	out := string(PrivateTaskPayload("51000000-0000-4000-8000-000000000001", raw))
	for _, secret := range []string{"old.test", "key=", "b64_json", "private"} {
		if strings.Contains(out, secret) {
			t.Fatal("capability in web projection", out)
		}
	}
	if !strings.Contains(out, "/runtime/v1/images/tasks/") {
		t.Fatal(out)
	}
}
