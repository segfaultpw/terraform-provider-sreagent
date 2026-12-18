# Read only: an organization admin sets the monthly cloud budget on the FinOps
# page. The amounts are exact decimal text, and the reading is null while there
# is no budget or no reading yet.
data "sreagent_cloud_budget" "this" {}

output "cloud_budget" {
  value = {
    budget_usd     = data.sreagent_cloud_budget.this.monthly_budget_usd
    state          = data.sreagent_cloud_budget.this.state
    consumed_usd   = data.sreagent_cloud_budget.this.consumed_usd
    projection_usd = data.sreagent_cloud_budget.this.projection_usd
  }
}
