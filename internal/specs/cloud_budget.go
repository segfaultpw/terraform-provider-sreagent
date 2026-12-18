package specs

import "github.com/segfaultpw/terraform-provider-sreagent/internal/engine"

// cloudBudgetRefusal is what the platform refuses the cloud budget for beside an older platform:
// the plan gate (the infrastructure suite, answered 403 like the security tools) and the
// operator's switch for the whole deployment, which answers its own sentence.
const cloudBudgetRefusal = "the organization's plan does not include the infrastructure suite (the platform answers 403), " +
	"or the operator switched cloud budgets off on this deployment (the platform then answers a sentence that says so)"

// CloudBudget is data.sreagent_cloud_budget. The platform publishes no Terraform type for it (an
// organization admin sets the budget on the FinOps page, and the state of the month is derived from
// the spend a daily job stores), so it is read only here, like the lead agent settings.
var CloudBudget = readSingleton("cloud_budget",
	"The organization's monthly cloud budget (AWS, in USD) as the FinOps page shows it: the budget, the tolerance, the severity of the over-budget alert, the cost labels and whether the board draws cost work first by default; the state of the month (on_pace, at_risk, over or not_measured), what has been spent so far, what remains, the burn rates over the last 3 and 7 complete days and the projected end of month, from the latest daily reading (as_of); and the accounts read. Months are UTC invoice months and today is never counted. Read only: an organization admin sets the budget on the FinOps page (or with the MCP tool update_cloud_budget), and the platform publishes no Terraform type for it. It reads what the daily job stored and calls nothing in AWS. Every reading attribute is null while there is no budget or no reading yet, and defaults is true while the organization has saved no budget of its own. Needs the infrastructure suite and platform v0.543.0.",
	"v0.543.0 or later", cloudBudgetRefusal,
	ro("monthly_budget_usd", engine.String, "The monthly budget in USD as an exact decimal text (for example \"1500.50\"), or null while there is no budget."),
	ro("tolerance_pct", engine.Int, "How far, in percent (0 to 100), the projection may pass the budget before the month is at risk. 5 until an admin chooses."),
	ro("over_severity", engine.String, "The severity of the alert raised when the month is over budget: medium or high. medium until an admin chooses."),
	ro("cost_labels", engine.StringList, "The labels that mark a card as cost work, 1 to 20. cost and migration until an admin chooses."),
	ro("board_reorder_default", engine.Bool, "Whether, while the month is at risk or over, the board draws cards with a cost label first in each working column for a person who has not chosen for themselves. On until an admin chooses."),
	ro("defaults", engine.Bool, "True while the organization has not saved a budget of its own and the platform's defaults apply."),
	ro("updated_at", engine.String, "When the budget last changed, or null while it holds the defaults."),
	ro("state", engine.String, "Where the month stands against the budget: on_pace, at_risk, over or not_measured; null while there is no budget or no reading."),
	ro("as_of", engine.String, "The day of the latest daily reading the state, spend and rates are read from, or null."),
	ro("consumed_usd", engine.String, "What has been spent so far this month, in USD as an exact decimal text, or null."),
	ro("remaining_usd", engine.String, "What remains of the budget, in USD as an exact decimal text (negative once over), or null."),
	ro("burn_rate_3d", engine.String, "The burn rate over the last 3 complete days as a multiple of the budget's own daily pace (1 is exactly on budget), as a decimal text, or null."),
	ro("burn_rate_7d", engine.String, "The burn rate over the last 7 complete days, read like burn_rate_3d, or null."),
	ro("projection_usd", engine.String, "The projected spend at the end of the month in USD as an exact decimal text, or null while the month has no complete day yet."),
	ro("coverage", engine.JSON, "How many of the known accounts are measured: an object with measured and known, or null."),
	ro("credits_counted", engine.Bool, "False while every counted account is read through Cost Explorer, which leaves out credits and refunds."),
	ro("accounts", engine.JSON, "The accounts read, each with account_id, source (cost_explorer or billing_metric), measured and why not (reason), payer (a consolidated payer), members_connected (how many of its member accounts are connected too), counted and consumed_usd."),
)
