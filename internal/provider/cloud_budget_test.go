package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/fakefacade"
	"github.com/segfaultpw/terraform-provider-sreagent/internal/specs"
)

const cloudBudgetData = "data.sreagent_cloud_budget.b"

const cloudBudgetConfig = "data \"sreagent_cloud_budget\" \"b\" {}\n" +
	"output \"measured\" {\n  value = jsondecode(data.sreagent_cloud_budget.b.coverage).measured\n}\n" +
	"output \"first_account\" {\n  value = jsondecode(data.sreagent_cloud_budget.b.accounts)[0].account_id\n}\n"

// The cloud budget is read whole and never written: the amounts are the platform's exact decimal
// text, the reading is what the daily job stored, and a read sends no write.
func TestCloudBudgetIsReadWholeAndNeverWritten(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Mutate("cloud_budget", "cloud_budget", func(r map[string]any) {
		r["monthly_budget_usd"] = "1500.50"
		r["tolerance_pct"] = 10
		r["over_severity"] = "high"
		r["cost_labels"] = []any{"cost", "migration", "finops"}
		r["board_reorder_default"] = false
		r["defaults"] = false
		r["updated_at"] = "2026-12-01T09:30:00Z"
		r["state"] = "at_risk"
		r["as_of"] = "2026-12-17"
		r["consumed_usd"] = "900.25"
		r["remaining_usd"] = "600.25"
		r["burn_rate_3d"] = "1.35"
		r["burn_rate_7d"] = "1.10"
		r["projection_usd"] = "1620.75"
		r["coverage"] = map[string]any{"measured": 2, "known": 3}
		r["credits_counted"] = false
		r["accounts"] = []any{map[string]any{
			"account_id": "111122223333", "source": "cost_explorer", "measured": true, "reason": nil,
			"payer": true, "members_connected": 1, "counted": true, "consumed_usd": "900.25",
		}}
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(f.URL) + cloudBudgetConfig,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(cloudBudgetData, "monthly_budget_usd", "1500.50"),
				resource.TestCheckResourceAttr(cloudBudgetData, "tolerance_pct", "10"),
				resource.TestCheckResourceAttr(cloudBudgetData, "over_severity", "high"),
				resource.TestCheckResourceAttr(cloudBudgetData, "cost_labels.#", "3"),
				resource.TestCheckResourceAttr(cloudBudgetData, "cost_labels.2", "finops"),
				resource.TestCheckResourceAttr(cloudBudgetData, "board_reorder_default", "false"),
				resource.TestCheckResourceAttr(cloudBudgetData, "defaults", "false"),
				resource.TestCheckResourceAttr(cloudBudgetData, "state", "at_risk"),
				resource.TestCheckResourceAttr(cloudBudgetData, "as_of", "2026-12-17"),
				resource.TestCheckResourceAttr(cloudBudgetData, "consumed_usd", "900.25"),
				resource.TestCheckResourceAttr(cloudBudgetData, "remaining_usd", "600.25"),
				resource.TestCheckResourceAttr(cloudBudgetData, "burn_rate_3d", "1.35"),
				resource.TestCheckResourceAttr(cloudBudgetData, "burn_rate_7d", "1.10"),
				resource.TestCheckResourceAttr(cloudBudgetData, "projection_usd", "1620.75"),
				resource.TestCheckResourceAttr(cloudBudgetData, "credits_counted", "false"),
				resource.TestCheckResourceAttr(cloudBudgetData, "configured", "true"),
				resource.TestCheckOutput("measured", "2"),
				resource.TestCheckOutput("first_account", "111122223333"),
				func(*terraform.State) error {
					for _, m := range []string{"POST", "PUT", "DELETE"} {
						if n := f.Calls(m, "cloud_budget"); n != 0 {
							return fmt.Errorf("a data source sent %d %s requests", n, m)
						}
					}
					return nil
				},
			),
		}},
	})
}

// An organization with no budget reads the defaults and null for every part of the reading, and
// the answer still counts as configured: every organization with the plan has the setting.
func TestCloudBudgetWithNoBudgetReadsTheDefaultsAndNullReadings(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Mutate("cloud_budget", "cloud_budget", func(r map[string]any) {
		r["monthly_budget_usd"] = nil
		r["tolerance_pct"] = 5
		r["over_severity"] = "medium"
		r["cost_labels"] = []any{"cost", "migration"}
		r["board_reorder_default"] = true
		r["defaults"] = true
		r["updated_at"] = nil
		for _, k := range []string{"state", "as_of", "consumed_usd", "remaining_usd", "burn_rate_3d", "burn_rate_7d", "projection_usd", "coverage"} {
			r[k] = nil
		}
		r["credits_counted"] = false
		r["accounts"] = []any{}
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(f.URL) + "data \"sreagent_cloud_budget\" \"b\" {}\n",
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckNoResourceAttr(cloudBudgetData, "monthly_budget_usd"),
				resource.TestCheckResourceAttr(cloudBudgetData, "tolerance_pct", "5"),
				resource.TestCheckResourceAttr(cloudBudgetData, "over_severity", "medium"),
				resource.TestCheckResourceAttr(cloudBudgetData, "cost_labels.#", "2"),
				resource.TestCheckResourceAttr(cloudBudgetData, "board_reorder_default", "true"),
				resource.TestCheckResourceAttr(cloudBudgetData, "defaults", "true"),
				resource.TestCheckNoResourceAttr(cloudBudgetData, "state"),
				resource.TestCheckNoResourceAttr(cloudBudgetData, "projection_usd"),
				resource.TestCheckNoResourceAttr(cloudBudgetData, "coverage"),
				resource.TestCheckResourceAttr(cloudBudgetData, "accounts", "[]"),
				resource.TestCheckResourceAttr(cloudBudgetData, "configured", "true"),
			),
		}},
	})
}

// The platform refuses the read for an organization whose plan lacks the infrastructure suite, and a
// platform from before the setting answers 404: each fails with a sentence that says which.
func TestCloudBudgetNamesThePlanRefusalAndTheRelease(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.RefusePlan("cloud_budget", "The infrastructure suite is not included in your plan.")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(f.URL) + "data \"sreagent_cloud_budget\" \"b\" {}\n",
			ExpectError: regexp.MustCompile(`(?s)Could\s+not\s+read\s+sreagent_cloud_budget.*infrastructure\s+suite\s+is\s+not\s+included\s+in\s+your\s+plan`),
		}},
	})

	g := fakefacade.New(t, specs.All())
	g.Remove("cloud_budget", "cloud_budget")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(g.URL) + "data \"sreagent_cloud_budget\" \"b\" {}\n",
			ExpectError: regexp.MustCompile(`(?s)does not serve cloud_budget.*v0\.543\.0 or later`),
		}},
	})
}
