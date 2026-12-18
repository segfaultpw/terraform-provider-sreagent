package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/fakefacade"
	"github.com/segfaultpw/terraform-provider-sreagent/internal/specs"
)

// The five settings the platform published ahead of 0.9.0: which Slack threads the ticket webhook
// may link a card to, how strictly an alert webhook delivery must be proven (and the SNS topics a
// signed one is accepted from), who may use the Slack commands, and what an alert an approved
// infrastructure apply explains does. Each is sent only when the block states it, read back, and
// left alone when the block leaves it out.

var zeroNineEnums = []struct {
	attr, defaultValue string
	values             []string
	bad                []string
}{
	{"slack_thread_link_scope", "own", []string{"any", "own"}, []string{"all", "Own", "channel", ""}},
	{"webhook_verification", "automation", []string{"always", "never", "automation"}, []string{"strict", "Always", "off", ""}},
	{"slack_command_readers", "members", []string{"workspace", "members"}, []string{"everyone", "Members", "admins", ""}},
	{"apply_explained_alerts", "quiet", []string{"notify", "quiet"}, []string{"loud", "Quiet", "off", ""}},
}

func TestTheFiveSettingsAddedInZeroNineTakeEachValueAndAreLeftAloneWhenLeftOut(t *testing.T) {
	for _, c := range zeroNineEnums {
		t.Run(c.attr, func(t *testing.T) {
			f := fakefacade.New(t, specs.All())
			cfg := func(v string) string { return orgSettingsConfig(f.URL, "  "+c.attr+" = \""+v+"\"") }
			other := func(n int) string { return orgSettingsConfig(f.URL, fmt.Sprintf("  alert_storm_threshold = %d", n)) }
			steps := []resource.TestStep{
				// The platform answers the default before anyone chooses, and an apply that names
				// something else sends nothing for it.
				{
					Config: other(12),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(orgSettings, c.attr, c.defaultValue),
						notSent(f, c.attr),
					),
				},
			}
			for _, v := range c.values {
				steps = append(steps,
					resource.TestStep{
						Config: cfg(v),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(orgSettings, c.attr, v),
							holds(f, c.attr, v),
						),
					},
					resource.TestStep{Config: cfg(v), ConfigPlanChecks: emptyPlan},
				)
			}
			last := c.values[len(c.values)-1]
			steps = append(steps,
				// Left out, the attribute keeps what the organization holds and sends nothing.
				resource.TestStep{
					Config: other(14),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(orgSettings, c.attr, last),
						notSent(f, c.attr),
					),
				},
				resource.TestStep{Config: other(14), ConfigPlanChecks: emptyPlan},
				resource.TestStep{ResourceName: orgSettings, ImportState: true, ImportStateId: "organization_settings", ImportStateVerify: true, Config: other(14)},
			)
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: factories, Steps: steps})
		})
	}
}

func TestTheFiveSettingsAddedInZeroNineRefuseAnyOtherValueAtPlan(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	for _, c := range zeroNineEnums {
		for _, bad := range c.bad {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{{
					Config:      orgSettingsConfig(f.URL, "  "+c.attr+" = \""+bad+"\""),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(`(?s)` + c.attr + `.*value\s+must\s+be\s+one\s+of`),
				}},
			})
		}
	}
	if n := f.Calls("PUT", "organization_settings"); n != 0 {
		t.Fatalf("a refused configuration still sent %d PUTs", n)
	}
}

const (
	topicAlerts = "arn:aws:sns:us-east-1:111122223333:alerts"
	topicAudit  = "arn:aws:sns:eu-west-1:111122223333:audit-trail.fifo"
	topicGov    = "arn:aws-us-gov:sns:us-gov-west-1:444455556666:gov_alerts"
)

// The platform stores a list sorted as text: us-gov before aws, then by region, so the three
// topics above are held as topicGov, topicAudit and topicAlerts.

func topicsConfig(url string, topics ...string) string {
	quoted := make([]string, 0, len(topics))
	for _, t := range topics {
		quoted = append(quoted, `"`+t+`"`)
	}
	return orgSettingsConfig(url, "  webhook_sns_topic_arns = ["+strings.Join(quoted, ", ")+"]")
}

// The platform stores the list sorted and without repeats, so the order a block writes does not
// matter, a repeat is not a change, [] clears it and a block that leaves it out keeps it.
func TestWebhookSNSTopicArnsRoundTripAsASetAndAreLeftAloneWhenLeftOut(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 12"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(orgSettings, "webhook_sns_topic_arns.#", "0"),
					notSent(f, "webhook_sns_topic_arns"),
				),
			},
			{
				// Written out of the platform's order, which is sorted as text.
				Config: topicsConfig(f.URL, topicAlerts, topicAudit),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(orgSettings, "webhook_sns_topic_arns.#", "2"),
					holds(f, "webhook_sns_topic_arns", []string{topicAudit, topicAlerts}),
				),
			},
			// The platform answers its own order, which is not the one the block wrote.
			{Config: topicsConfig(f.URL, topicAlerts, topicAudit), ConfigPlanChecks: emptyPlan},
			{Config: topicsConfig(f.URL, topicAudit, topicAlerts), ConfigPlanChecks: emptyPlan},
			{
				Config: topicsConfig(f.URL, topicGov, topicAudit, topicAlerts),
				Check:  holds(f, "webhook_sns_topic_arns", []string{topicGov, topicAudit, topicAlerts}),
			},
			{
				// Left out, the list keeps what the platform holds and is not sent.
				Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 14"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(orgSettings, "webhook_sns_topic_arns.#", "3"),
					notSent(f, "webhook_sns_topic_arns"),
				),
			},
			{Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 14"), ConfigPlanChecks: emptyPlan},
			{ResourceName: orgSettings, ImportState: true, ImportStateId: "organization_settings", ImportStateVerify: true, Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 14")},
			{
				Config: orgSettingsConfig(f.URL, "  webhook_sns_topic_arns = []"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(orgSettings, "webhook_sns_topic_arns.#", "0"),
					holds(f, "webhook_sns_topic_arns", []string{}),
				),
			},
			{Config: orgSettingsConfig(f.URL, "  webhook_sns_topic_arns = []"), ConfigPlanChecks: emptyPlan},
		},
	})
}

func TestWebhookSNSTopicArnsRefuseWhatThePlatformRefusesAtPlan(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	tooMany := make([]string, 0, 51)
	for i := 0; i < 51; i++ {
		tooMany = append(tooMany, fmt.Sprintf("arn:aws:sns:us-east-1:111122223333:topic-%d", i))
	}
	for name, c := range map[string]struct {
		topics []string
		want   string
	}{
		"not an arn":        {[]string{"alerts"}, `is not an SNS topic ARN`},
		"another service":   {[]string{"arn:aws:sqs:us-east-1:111122223333:alerts"}, `is not an SNS topic ARN`},
		"a short account":   {[]string{"arn:aws:sns:us-east-1:1111:alerts"}, `is not an SNS topic ARN`},
		"another partition": {[]string{"arn:aws-cn:sns:cn-north-1:111122223333:alerts"}, `is not an SNS topic ARN`},
		"a bad topic name":  {[]string{"arn:aws:sns:us-east-1:111122223333:al erts"}, `is not an SNS topic ARN`},
		"over fifty":        {tooMany, `at\s+most\s+50`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{{
					Config:      topicsConfig(f.URL, c.topics...),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(`(?s)webhook_sns_topic_arns.*` + c.want),
				}},
			})
		})
	}
	if n := f.Calls("PUT", "organization_settings"); n != 0 {
		t.Fatalf("a refused configuration still sent %d PUTs", n)
	}
}

// The data source answers all five, and destroying the resource leaves them in place.
func TestTheFiveSettingsAddedInZeroNineAreReadByTheDataSourceAndLeftInPlaceOnDestroy(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: orgSettingsConfig(f.URL, strings.Join([]string{
				`  slack_thread_link_scope = "any"`,
				`  webhook_verification = "always"`,
				`  webhook_sns_topic_arns = ["` + topicAlerts + `"]`,
				`  slack_command_readers = "workspace"`,
				`  apply_explained_alerts = "notify"`,
			}, "\n"))},
			{
				Config: providerBlock(f.URL) + "data \"sreagent_organization_settings\" \"o\" {}\n",
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(orgData, "slack_thread_link_scope", "any"),
					resource.TestCheckResourceAttr(orgData, "webhook_verification", "always"),
					resource.TestCheckResourceAttr(orgData, "webhook_sns_topic_arns.0", topicAlerts),
					resource.TestCheckResourceAttr(orgData, "slack_command_readers", "workspace"),
					resource.TestCheckResourceAttr(orgData, "apply_explained_alerts", "notify"),
					holds(f, "slack_thread_link_scope", "any"),
					holds(f, "webhook_verification", "always"),
					holds(f, "webhook_sns_topic_arns", []string{topicAlerts}),
					holds(f, "slack_command_readers", "workspace"),
					holds(f, "apply_explained_alerts", "notify"),
				),
			},
		},
	})
}

// A configuration written for 0.8.0 names none of the five settings, and upgrading plans nothing
// for it whatever the platform holds (a stricter webhook mode, listed topics, open Slack
// commands), and sends none of them.
func TestAConfigurationThatNamesNoneOfTheFiveSettingsAddedInZeroNineSendsNone(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	f.Mutate("organization_settings", "organization_settings", func(r map[string]any) {
		r["slack_thread_link_scope"] = "any"
		r["webhook_verification"] = "never"
		r["webhook_sns_topic_arns"] = []any{topicAlerts, topicAudit}
		r["slack_command_readers"] = "workspace"
		r["apply_explained_alerts"] = "notify"
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 12"),
				Check: func(*terraform.State) error {
					for _, k := range []string{"slack_thread_link_scope", "webhook_verification", "webhook_sns_topic_arns", "slack_command_readers", "apply_explained_alerts"} {
						if orgPutHas(f, k) {
							return fmt.Errorf("%s was sent without being configured", k)
						}
					}
					return nil
				},
			},
			{Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 12"), ConfigPlanChecks: emptyPlan},
			{
				Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 13"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(orgSettings, "webhook_verification", "never"),
					resource.TestCheckResourceAttr(orgSettings, "webhook_sns_topic_arns.#", "2"),
					holds(f, "webhook_verification", "never"),
					holds(f, "webhook_sns_topic_arns", []string{topicAlerts, topicAudit}),
				),
			},
		},
	})
}

// A platform from before the settings answers none of them: they read as null, nothing else
// changes, and setting one shows the platform's own refusal.
func TestTheFiveSettingsAddedInZeroNineAgainstAnOlderPlatform(t *testing.T) {
	names := []string{"slack_thread_link_scope", "webhook_verification", "webhook_sns_topic_arns", "slack_command_readers", "apply_explained_alerts"}
	older := func(t *testing.T) *fakefacade.Fake {
		g := fakefacade.New(t, specs.All())
		g.Mutate("organization_settings", "organization_settings", func(r map[string]any) {
			for _, n := range names {
				delete(r, n)
			}
		})
		g.Undeclare("organization_settings", names...)
		return g
	}
	f := older(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 12"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(orgSettings, "slack_thread_link_scope"),
					resource.TestCheckNoResourceAttr(orgSettings, "webhook_verification"),
					resource.TestCheckNoResourceAttr(orgSettings, "webhook_sns_topic_arns.#"),
					resource.TestCheckNoResourceAttr(orgSettings, "slack_command_readers"),
					resource.TestCheckNoResourceAttr(orgSettings, "apply_explained_alerts"),
				),
			},
			{Config: orgSettingsConfig(f.URL, "  alert_storm_threshold = 12"), ConfigPlanChecks: emptyPlan},
		},
	})
	for _, c := range []struct{ attr, line string }{
		{"slack_thread_link_scope", `  slack_thread_link_scope = "any"`},
		{"webhook_verification", `  webhook_verification = "always"`},
		{"webhook_sns_topic_arns", `  webhook_sns_topic_arns = ["` + topicAlerts + `"]`},
		{"slack_command_readers", `  slack_command_readers = "workspace"`},
		{"apply_explained_alerts", `  apply_explained_alerts = "notify"`},
	} {
		t.Run(c.attr, func(t *testing.T) {
			g := older(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{{
					Config:      orgSettingsConfig(g.URL, c.line),
					ExpectError: regexp.MustCompile(`(?s)` + c.attr + `\s+is\s+not\s+an\s+argument\s+this\s+tool\s+declares`),
				}},
			})
		})
	}
}

// Settings of one apply are written together: a block that states all five sends all five in one
// write, and the platform holds each.
func TestTheFiveSettingsAddedInZeroNineAreWrittenTogether(t *testing.T) {
	f := fakefacade.New(t, specs.All())
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: orgSettingsConfig(f.URL, strings.Join([]string{
				`  slack_thread_link_scope = "any"`,
				`  webhook_verification = "always"`,
				`  webhook_sns_topic_arns = ["` + topicAudit + `", "` + topicAlerts + `"]`,
				`  slack_command_readers = "workspace"`,
				`  apply_explained_alerts = "notify"`,
			}, "\n")),
			Check: resource.ComposeTestCheckFunc(
				func(*terraform.State) error {
					body := f.LastBody("PUT", "organization_settings")
					for k, want := range map[string]string{"slack_thread_link_scope": "any", "webhook_verification": "always", "slack_command_readers": "workspace", "apply_explained_alerts": "notify"} {
						if body[k] != want {
							return fmt.Errorf("%s sent as %v, want %s", k, body[k], want)
						}
					}
					if list, _ := body["webhook_sns_topic_arns"].([]any); len(list) != 2 {
						return fmt.Errorf("webhook_sns_topic_arns sent as %v", body["webhook_sns_topic_arns"])
					}
					return nil
				},
				holds(f, "webhook_sns_topic_arns", []string{topicAudit, topicAlerts}),
			),
		}},
	})
}
