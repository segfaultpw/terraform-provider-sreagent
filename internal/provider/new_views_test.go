package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/fakefacade"
	"github.com/segfaultpw/terraform-provider-sreagent/internal/specs"
)

// The three views of 0.10.0 are read whole and never written.
func TestTheAutonomySetupAndIdentityViewsAreReadAndNeverWritten(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Seed("autonomy_choices", map[string]any{
		"id": "1", "area": "finops", "environment": "production", "label": "FinOps", "choice": "ask", "source": "choice",
		"origin": "admin", "hold_held": true, "confirmed_count": 2, "asked_count": nil, "decided_by": "a@example.com",
		"decided_at": "2026-12-23T10:00:00Z", "lock_version": 3,
	})
	f.Seed("recommended_setup", map[string]any{
		"id": "digest", "key": "digest", "group": "security", "title": "Security digest", "why": "Nobody is told.",
		"does": []any{"Sends a digest"}, "bounds": []any{}, "cost": nil, "risks": []any{}, "writes": map[string]any{"enabled": true},
		"needs": []any{}, "state": "waiting", "decided_by": nil, "decided_at": nil, "digest": "abc",
	})
	f.Seed("identity_sources", map[string]any{
		"id": "s1", "provider_type": "okta", "provider_name": "Okta", "name": "corp", "domain": "example.com", "tenant_id": nil,
		"status": "ok", "last_error": nil, "last_attempt_at": nil, "last_read_in_full_at": nil, "measured": []any{"people"},
		"missing": []any{}, "has_credential": true, "watched_groups_count": 1, "applications_count": 2, "people_count": 30,
		"without_second_step_count": 4, "administrators_count": 3, "left_count": 5,
	})
	cfg := providerBlock(f.URL) + "data \"sreagent_autonomy_choices\" \"c\" {}\ndata \"sreagent_recommended_setup\" \"r\" {}\ndata \"sreagent_identity_sources\" \"i\" {}\n"
	const choices, setup, sources = "data.sreagent_autonomy_choices.c", "data.sreagent_recommended_setup.r", "data.sreagent_identity_sources.i"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: cfg,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(choices, "items.0.choice", "ask"),
				resource.TestCheckResourceAttr(choices, "items.0.confirmed_count", "2"),
				resource.TestCheckNoResourceAttr(choices, "items.0.asked_count"),
				resource.TestCheckResourceAttr(setup, "items.0.id", "digest"),
				resource.TestCheckResourceAttr(setup, "items.0.state", "waiting"),
				resource.TestCheckResourceAttr(setup, "items.0.writes", `{"enabled":true}`),
				resource.TestCheckNoResourceAttr(setup, "items.0.cost"),
				resource.TestCheckResourceAttr(sources, "items.0.id", "s1"),
				resource.TestCheckResourceAttr(sources, "items.0.without_second_step_count", "4"),
				resource.TestCheckResourceAttr(sources, "items.0.measured", `["people"]`),
				func(*terraform.State) error {
					for _, key := range []string{"autonomy_choices", "recommended_setup", "identity_sources"} {
						for _, m := range []string{"POST", "PUT", "DELETE"} {
							if n := f.Calls(m, key); n != 0 {
								return fmt.Errorf("a data source sent %d %s requests to %s", n, m, key)
							}
						}
					}
					return nil
				},
			),
		}},
	})
}
