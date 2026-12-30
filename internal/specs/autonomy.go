package specs

import "github.com/segfaultpw/terraform-provider-sreagent/internal/engine"

const selfHealingFeature = "the self-healing feature"

// areaSetting is a writable field of the area that the contract marks terraform_read_only:
// an organization admin decides it, and an API key is refused, so it is only read here.
func areaSetting(name string, k engine.Kind, desc string) engine.Attr {
	return engine.Attr{Name: name, Kind: k, Computed: true, UpdateOnly: true, Description: desc + " Changed by an organization admin in the app."}
}

// AutonomyAreas mirrors x-sreagent-resources.autonomy_areas. The contract publishes a
// Terraform type whose every field is read only, so the resource adopts a row, sends
// nothing and leaves it in place.
var AutonomyAreas = func() engine.Spec {
	tier := areaSetting("tier", engine.String, "The tier in force for the area.")
	// The contract's update body accepts null here, so the attribute is Clearable; nothing is ever sent.
	tier.Clearable = true
	return engine.Spec{
		Key: "autonomy_areas", TypeName: "autonomy_area", ListName: "autonomy_areas",
		Description: "One area of the Self-healing page: its switch, tier, hourly budget, pause, action overrides, pinned connectors and repository, and settings. Every attribute but area is read only, because an organization admin decides them in the app and the platform refuses them from an API key. Creating the resource reads the area and writes nothing, and destroying it leaves the area as it is. Needs the self-healing feature.",
		Shape:       engine.NaturalKey, IDAttr: "area", Lifecycle: true, MinPlatform: "v0.565.0",
		PlanFeature: selfHealingFeature,
		AdoptOnly:   true, AdoptFixed: true, AdoptHint: "data.sreagent_autonomy_areas lists the areas the platform has.",
		LeaveOnDestroy:  "Change the area in the app.",
		ReadDescription: "Every area of the Self-healing page with its switch, tier, hourly budget, pause, action overrides, pinned connectors and repository, settings and the actions it may take. Read only: an organization admin changes an area in the app. Needs the self-healing feature.",
		Attrs: []engine.Attr{
			{Name: "area", Kind: engine.String, Address: true, Required: true, CreateOnly: true, Description: "The area's key."},
			areaSetting("enabled", engine.Bool, "The area's switch."),
			tier,
			areaSetting("max_actions_per_hour", engine.Int, "The hourly budget of actions."),
			areaSetting("action_overrides", engine.JSON, "The overrides of the area's actions, by action key."),
			areaSetting("connector_ids", engine.JSON, "The pinned connectors, by connector type."),
			areaSetting("repos", engine.JSON, "The pinned repository."),
			areaSetting("settings", engine.JSON, "The area's own settings."),
			ro("actions", engine.JSON, "The actions the area may take."),
			ro("agent", engine.JSON, "The area's agent, or null."),
			ro("available", engine.Bool, "Whether the organization can use the area."),
			ro("key", engine.String, "The area's key as the platform answers it."),
			ro("kind", engine.String, "The kind of area."),
			ro("label", engine.String, "The area's name."),
			ro("locked_reason", engine.String, "Why the area is locked, or null."),
			ro("managed_with", engine.String, "Where the area is managed when not here, or null."),
			ro("paused", engine.Bool, "Whether the area is paused."),
			ro("paused_at", engine.String, "When the area was paused, or null."),
			ro("paused_reason", engine.String, "Why the area is paused, or null."),
			ro("status", engine.String, "The area's status."),
			ro("tier_override", engine.String, "The tier set on the area itself, or null when it follows the organization."),
		},
	}
}()

// AutonomyChoices is data.sreagent_autonomy_choices: what applies to each area and
// environment, a view with no row to address.
var AutonomyChoices = engine.Spec{
	Key: "autonomy_choices", TypeName: "autonomy_choice", ListName: "autonomy_choices",
	Description: "For every autonomy area, for production and for everything else, what SRE Agent does by itself and who chose it; a row is named by area and environment, and its id is empty. Needs the self-healing feature.",
	Shape:       engine.Generated, View: true,
	Attrs: []engine.Attr{
		ro("area", engine.String, "The area's key."),
		ro("environment", engine.String, "The environment the row is about."),
		ro("label", engine.String, "The area's name."),
		ro("choice", engine.String, "What applies: never, ask, do or custom."),
		ro("source", engine.String, "Where it comes from: choice (a person chose it), switch (recorded by a save where nobody had chosen) or policies."),
		ro("origin", engine.String, "How the stored choice was made, or null."),
		ro("hold_held", engine.Bool, "Whether held actions keep asking."),
		ro("confirmed_count", engine.Int, "How many action keys were confirmed, or null."),
		ro("asked_count", engine.Int, "How many action keys a do left asking, or null."),
		ro("decided_by", engine.String, "Who chose, or null."),
		ro("decided_at", engine.String, "When it was chosen, or null."),
		ro("lock_version", engine.Int, "The stored row's version, or null."),
	},
}

// RecommendedSetup is data.sreagent_recommended_setup: the Recommended setup page, read only.
var RecommendedSetup = engine.Spec{
	Key: "recommended_setup", TypeName: "recommended_setup", ListName: "recommended_setup",
	Description: "What SRE Agent recommends switching on for the organization, as the Recommended setup page shows it; nothing here is on until someone accepts it in the app. Needs an organization admin's API key.",
	Shape:       engine.Generated, View: true, ListIDAttr: "key",
	Attrs: []engine.Attr{
		ro("key", engine.String, "The item's key."),
		ro("group", engine.String, "The group the item is listed under."),
		ro("title", engine.String, "The item's title."),
		ro("why", engine.String, "Why it is recommended."),
		ro("does", engine.JSON, "What it does."),
		ro("bounds", engine.JSON, "What bounds it."),
		ro("cost", engine.JSON, "What it costs, or null."),
		ro("risks", engine.JSON, "What can go wrong."),
		ro("writes", engine.JSON, "The exact values accepting it writes."),
		ro("needs", engine.JSON, "What is missing before it can be accepted."),
		ro("state", engine.String, "waiting, needs, on or not_now."),
		ro("decided_by", engine.String, "Who decided, or null."),
		ro("decided_at", engine.String, "When it was decided, or null."),
		ro("digest", engine.String, "The digest of what was read."),
	},
	ExtraAttrs: []engine.Attr{
		{Name: "unread", Kind: engine.JSON, Computed: true, Description: "What could not be read."},
	},
}
