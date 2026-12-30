package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/fakefacade"
	"github.com/segfaultpw/terraform-provider-sreagent/internal/specs"
)

func sent(f *fakefacade.Fake, key string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if body := f.LastBody("PUT", key); !reflect.DeepEqual(body, want) {
			return fmt.Errorf("%s was sent %v, want %v", key, body, want)
		}
		return nil
	}
}

func TestSecurityFixSettingsWriteOnlyWhatIsStatedAndAreLeftInPlace(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Mutate("security_fix_settings", "security_fix_settings", func(r map[string]any) {
		r["pull_requests"], r["cards"], r["defaults"] = true, true, true
	})
	const addr = "sreagent_security_fix_settings.s"
	cfg := func(body string) string {
		return providerBlock(f.URL) + "resource \"sreagent_security_fix_settings\" \"s\" {\n" + body + "}\n"
	}
	body := "  pull_requests    = false\n  repositories_off = [\"Acme/Web\", \"acme/api\"]\n"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg(body), Check: resource.ComposeAggregateTestCheckFunc(
				sent(f, "security_fix_settings", map[string]any{"pull_requests": false, "repositories_off": []any{"Acme/Web", "acme/api"}}),
				resource.TestCheckResourceAttr(addr, "cards", "true"),
				resource.TestCheckResourceAttr(addr, "repositories_off.0", "Acme/Web"),
			)},
			// The platform answers its own spelling and order.
			{Config: cfg(body), ConfigPlanChecks: emptyPlan},
			{Config: cfg("  pull_requests    = false\n  repositories_off = []\n"), Check: sent(f, "security_fix_settings", map[string]any{"repositories_off": []any{}})},
			{ResourceName: addr, ImportState: true, ImportStateId: "security_fix_settings", ImportStateVerify: true, Config: cfg("  pull_requests    = false\n  repositories_off = []\n")},
			{Config: providerBlock(f.URL), Check: func(*terraform.State) error {
				if f.Row("security_fix_settings", "security_fix_settings")["pull_requests"] != false {
					return fmt.Errorf("the destroy changed the settings")
				}
				return nil
			}},
		},
	})
}

func TestComplianceSettingsAdoptAndKeepWhatIsLeftOut(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Mutate("compliance_settings", "compliance_settings", func(r map[string]any) {
		r["frameworks"], r["reminder_lead_days"], r["retention_days"], r["followed"] = nil, 14, 2190, []any{"soc2"}
		r["share_links_enabled"] = false
	})
	const addr = "sreagent_compliance_settings.c"
	cfg := func(body string) string {
		return providerBlock(f.URL) + "resource \"sreagent_compliance_settings\" \"c\" {\n" + body + "}\n"
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg("  reminder_lead_days = 30\n"), Check: resource.ComposeAggregateTestCheckFunc(
				sent(f, "compliance_settings", map[string]any{"reminder_lead_days": json.Number("30")}),
				resource.TestCheckNoResourceAttr(addr, "frameworks.#"),
				resource.TestCheckResourceAttr(addr, "retention_days", "2190"),
				resource.TestCheckResourceAttr(addr, "followed.0", "soc2"),
			)},
			{Config: cfg("  reminder_lead_days = 30\n"), ConfigPlanChecks: emptyPlan},
			{Config: cfg("  frameworks = [\"soc2\", \"cis_aws\"]\n"), Check: resource.TestCheckResourceAttr(addr, "frameworks.#", "2")},
			{Config: cfg("  frameworks = [\"hipaa\"]\n"), ExpectError: regexp.MustCompile(`(?s)iso27001_2022`)},
			{Config: cfg("  frameworks = [\"soc2\", \"cis_aws\"]\n"), ConfigPlanChecks: emptyPlan},
			{ResourceName: addr, ImportState: true, ImportStateId: "compliance_settings", ImportStateVerify: true, Config: cfg("  frameworks = [\"soc2\", \"cis_aws\"]\n")},
		},
	})
}

func TestDependencySettingsRefuseARepositoryOnBothListsAndWriteTheDifference(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Mutate("dependency_settings", "dependency_settings", func(r map[string]any) {
		r["reading"], r["github_alerts"], r["defaults"] = "all", true, true
	})
	const addr = "sreagent_dependency_settings.d"
	cfg := func(body string) string {
		return providerBlock(f.URL) + "resource \"sreagent_dependency_settings\" \"d\" {\n" + body + "}\n"
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      cfg("  repositories_on  = [\"acme/web\"]\n  repositories_off = [\"Acme/Web\"]\n"),
				ExpectError: regexp.MustCompile(`(?s)cannot\s+be\s+switched\s+both\s+on\s+and\s+off`),
			},
			{Config: cfg("  reading = \"selected\"\n  repositories_on = [\"acme/web\"]\n"), Check: resource.ComposeAggregateTestCheckFunc(
				sent(f, "dependency_settings", map[string]any{"reading": "selected", "repositories_on": []any{"acme/web"}}),
				resource.TestCheckResourceAttr(addr, "github_alerts", "true"),
			)},
			{Config: cfg("  reading = \"selected\"\n  repositories_on = [\"acme/web\"]\n"), ConfigPlanChecks: emptyPlan},
			{Config: cfg("  reading = \"selected\"\n  repositories_on = [\"acme/web\"]\n  github_alerts = false\n"), Check: sent(f, "dependency_settings", map[string]any{"github_alerts": false})},
			{ResourceName: addr, ImportState: true, ImportStateId: "dependency_settings", ImportStateVerify: true, Config: cfg("  reading = \"selected\"\n  repositories_on = [\"acme/web\"]\n  github_alerts = false\n")},
		},
	})
}
