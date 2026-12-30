package specs

import "github.com/segfaultpw/terraform-provider-sreagent/internal/engine"

const complianceFeature = "the compliance feature"

// complianceRefusal is the plan gate of the compliance resources.
const complianceRefusal = "the organization's plan does not include compliance (the platform answers 403)"

// frameworks are the compliance frameworks, in the order the update body publishes them.
var frameworks = []string{"iso27001_2022", "soc2", "cis_aws", "nist_csf_2"}

// ComplianceSettings is data.sreagent_compliance_settings and sreagent_compliance_settings.
var ComplianceSettings = func() engine.Spec {
	sp := readSingleton("compliance_settings",
		"The compliance settings: the frameworks the organization follows and how many days ahead owners are reminded. As a resource it adopts the settings the organization has: an attribute left out is left as it is, and destroying the resource leaves them in place. Evidence retention and share links are read only here, because a person with a second step changes them on the Compliance page. Needs the compliance feature.",
		"v0.576.0 or later", complianceRefusal,
		engine.Attr{Name: "frameworks", Kind: engine.StringList, OneOf: frameworks, Description: "The frameworks the organization follows, at least one; null means all four, and once set Terraform does not return it to null."},
		engine.Attr{Name: "reminder_lead_days", Kind: engine.Int, Description: "How many days ahead owners are reminded, 1 to 60."},
		ro("followed", engine.StringList, "The frameworks in force."),
		ro("retention_days", engine.Int, "How many days evidence is kept."),
		ro("share_links_enabled", engine.Bool, "Whether share links are on."),
		ro("updated_at", engine.String, "When the settings last changed, or null."),
	)
	sp.Lifecycle = true
	sp.PlanFeature = complianceFeature
	sp.PlanAdoption = true
	sp.DestroyNote = "The frameworks and the reminder days stay as they are."
	sp.ReadDescription = "The compliance settings: the frameworks the organization follows, evidence retention, the reminder lead time and whether share links are on." + dataSourceNote("compliance_settings")
	return sp
}()

// IdentitySources is data.sreagent_identity_sources: the identity providers connected for
// compliance evidence, which only a person connects.
var IdentitySources = engine.Spec{
	Key: "identity_sources", TypeName: "identity_source", ListName: "identity_sources",
	Description: "The identity providers connected for compliance evidence, whether each works and what was read, naming nobody; a person connects them on the Compliance sources page. Needs the compliance feature.",
	Shape:       engine.Generated, View: true,
	Attrs: []engine.Attr{
		ro("provider_type", engine.String, "The provider's type."),
		ro("provider_name", engine.String, "The provider's name."),
		ro("name", engine.String, "The source's name."),
		ro("domain", engine.String, "The domain, or null."),
		ro("tenant_id", engine.String, "The tenant id, or null."),
		ro("status", engine.String, "Whether the source works."),
		ro("last_error", engine.String, "The last error, or null."),
		ro("last_attempt_at", engine.String, "When it was last read, or null."),
		ro("last_read_in_full_at", engine.String, "When it was last read in full, or null."),
		ro("measured", engine.JSON, "What could be read."),
		ro("missing", engine.JSON, "What could not be read."),
		ro("has_credential", engine.Bool, "Whether a credential is stored."),
		ro("watched_groups_count", engine.Int, "How many groups are watched."),
		ro("applications_count", engine.Int, "How many applications it lists."),
		ro("people_count", engine.Int, "How many people it lists."),
		ro("without_second_step_count", engine.Int, "How many people have no second sign-in step."),
		ro("administrators_count", engine.Int, "How many administrators it lists."),
		ro("left_count", engine.Int, "How many people left."),
	},
}
