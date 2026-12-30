package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/fakefacade"
	"github.com/segfaultpw/terraform-provider-sreagent/internal/specs"
)

const (
	areaResource = "sreagent_autonomy_area.a"
	areasData    = "data.sreagent_autonomy_areas.all"
)

func areaRow(key string) map[string]any {
	return map[string]any{
		"id": key, "area": key, "key": key, "kind": "area", "label": "FinOps", "available": true,
		"enabled": true, "tier": "guardrailed", "tier_override": nil, "max_actions_per_hour": 5,
		"action_overrides": map[string]any{}, "connector_ids": map[string]any{}, "repos": map[string]any{},
		"settings": map[string]any{"nonprod_tags": "staging"}, "actions": []any{}, "agent": nil,
		"locked_reason": nil, "managed_with": nil, "paused": false, "paused_at": nil, "paused_reason": nil, "status": "on",
	}
}

func areaConfig(url, area string) string {
	return providerBlock(url) + fmt.Sprintf("resource \"sreagent_autonomy_area\" \"a\" {\n  area = %q\n}\n", area)
}

// An area is decided by a person, so the resource reads it, sends nothing and leaves it.
func TestAnAutonomyAreaIsAdoptedReadAndNeverWritten(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Seed("autonomy_areas", areaRow("finops"))
	cfg := areaConfig(f.URL, "finops")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		TerraformVersionChecks:   childAccessVersions,
		Steps: []resource.TestStep{
			{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(areaResource, "id", "finops"),
				resource.TestCheckResourceAttr(areaResource, "enabled", "true"),
				resource.TestCheckResourceAttr(areaResource, "tier", "guardrailed"),
				resource.TestCheckResourceAttr(areaResource, "max_actions_per_hour", "5"),
				resource.TestCheckResourceAttr(areaResource, "settings", `{"nonprod_tags":"staging"}`),
			)},
			{Config: cfg, ConfigPlanChecks: emptyPlan},
			{ResourceName: areaResource, ImportState: true, ImportStateId: "finops", ImportStateVerify: true, Config: cfg},
			{ResourceName: areaResource, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity, Config: cfg},
			{Config: cfg + "data \"sreagent_autonomy_areas\" \"all\" {}\n", Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(areasData, "items.#", "1"),
				resource.TestCheckResourceAttr(areasData, "items.0.id", "finops"),
				resource.TestCheckResourceAttr(areasData, "items.0.area", "finops"),
				resource.TestCheckResourceAttr(areasData, "items.0.status", "on"),
			)},
			{Config: providerBlock(f.URL), Check: func(*terraform.State) error {
				for _, m := range []string{"POST", "PUT", "DELETE"} {
					if n := f.Calls(m, "autonomy_areas"); n != 0 {
						return fmt.Errorf("a read only area was sent %d %s requests", n, m)
					}
				}
				if f.Row("autonomy_areas", "finops") == nil {
					return fmt.Errorf("the destroy removed the area")
				}
				return nil
			}},
			{Config: areaConfig(f.URL, "ghost"), ExpectError: regexp.MustCompile(`(?s)no\s+sreagent_autonomy_area\s+for\s+ghost.*Name\s+one\s+the\s+platform\s+has`)},
		},
	})
}

func TestAnAutonomyAreaSettingCannotBeConfigured(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Seed("autonomy_areas", areaRow("finops"))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		TerraformVersionChecks:   childAccessVersions,
		Steps: []resource.TestStep{{
			Config:      providerBlock(f.URL) + "resource \"sreagent_autonomy_area\" \"a\" {\n  area = \"finops\"\n  enabled = false\n}\n",
			ExpectError: regexp.MustCompile(`(?s)Invalid Configuration for Read-Only Attribute|read-only`),
		}},
	})
}

// A row the platform no longer has was removed by the platform, not unlinked by a person.
func TestARemovedAutonomyAreaSaysThePlatformRemovedIt(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	d := newDirect(t, specs.AutonomyAreas, f)
	state := tfsdk.State{Schema: d.schema.Schema, Raw: d.value(map[string]tftypes.Value{
		"id":   tftypes.NewValue(tftypes.String, "gone"),
		"area": tftypes.NewValue(tftypes.String, "gone"),
	})}
	resp := fwresource.ReadResponse{State: state}
	d.res.Read(context.Background(), fwresource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
		t.Fatalf("diagnostics %v, state %v", resp.Diagnostics, resp.State.Raw)
	}
	if got := fmt.Sprint(resp.Diagnostics.Warnings()[0].Detail()); !strings.Contains(got, "the platform removed it") {
		t.Fatalf("warning = %q", got)
	}
}
