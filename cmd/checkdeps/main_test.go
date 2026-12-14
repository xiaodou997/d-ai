package main

import "testing"

func TestWorkspaceContentLayersCannotInheritLegacyAdminAccess(t *testing.T) {
	for _, rule := range dependencyRules() {
		if rule.Name != "workspace-content-layer-direction" {
			continue
		}
		for _, layer := range []string{"domain", "ports", "application", "domain/assistant", "application/assistant"} {
			from := modulePrefix + "ai/workspace/" + layer
			for _, target := range []string{"auth", "ai/workspace", "ai/workspace/adapters/postgres", "ai/transport"} {
				if !rule.Match(from, modulePrefix+target) {
					t.Fatalf("%s -> %s must be rejected", from, target)
				}
			}
		}
		if rule.Match(modulePrefix+"ai/workspace/application", modulePrefix+"ai/workspace/ports") {
			t.Fatal("application -> ports must be allowed")
		}
		if rule.Match(modulePrefix+"ai/workspace/ports", modulePrefix+"ai/workspace/domain") {
			t.Fatal("ports -> domain must be allowed")
		}
		if !rule.Match(modulePrefix+"ai/workspace/domain", modulePrefix+"ai/workspace/application") {
			t.Fatal("domain -> application must be rejected")
		}
		return
	}
	t.Fatal("workspace layer rule is not registered")
}

func TestDependencyRulesRejectNewTransportPersistenceEdge(t *testing.T) {
	rules := dependencyRules()
	for _, rule := range rules {
		if rule.Name != "transport-must-not-own-persistence" {
			continue
		}
		if !rule.Match(modulePrefix+"transport", modulePrefix+"billing/pg") {
			t.Fatal("transport -> billing/pg must be rejected")
		}
		if rule.Match(modulePrefix+"billing/service", modulePrefix+"billing/pg") {
			t.Fatal("application package must not be classified as transport")
		}
		return
	}
	t.Fatal("transport persistence rule not registered")
}

func TestDependencyRulesRejectInfrastructureFromInnerLayers(t *testing.T) {
	for _, rule := range dependencyRules() {
		if rule.Name != "inner-layers-must-not-import-infrastructure" {
			continue
		}
		if !rule.Match(modulePrefix+"catalog/domain", "github.com/jackc/pgx/v5/pgxpool") {
			t.Fatal("domain -> pgxpool must be rejected")
		}
		if rule.Match(modulePrefix+"catalog/application", modulePrefix+"catalog/domain") {
			t.Fatal("application -> domain should remain allowed")
		}
		return
	}
	t.Fatal("inner-layer rule not registered")
}

func TestDependencyRulesRejectInfrastructureFromAITransport(t *testing.T) {
	for _, rule := range dependencyRules() {
		if rule.Name != "transport-must-not-import-infrastructure" {
			continue
		}
		from := modulePrefix + "ai/transport"
		for _, dependency := range []string{
			"github.com/jackc/pgx/v5",
			"github.com/jackc/pgx/v5/pgtype",
			"github.com/redis/go-redis/v9",
		} {
			if !rule.Match(from, dependency) {
				t.Fatalf("AI transport -> %s must be rejected", dependency)
			}
		}
		return
	}
	t.Fatal("transport infrastructure rule not registered")
}
