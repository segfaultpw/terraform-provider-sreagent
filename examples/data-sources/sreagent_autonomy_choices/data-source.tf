data "sreagent_autonomy_choices" "all" {}

output "areas_that_act_by_themselves" {
  value = [for c in data.sreagent_autonomy_choices.all.items : "${c.area} (${c.environment})" if c.choice == "do"]
}
