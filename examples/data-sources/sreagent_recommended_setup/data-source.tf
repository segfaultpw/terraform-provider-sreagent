data "sreagent_recommended_setup" "all" {}

output "waiting_recommendations" {
  value = [for r in data.sreagent_recommended_setup.all.items : r.title if r.state == "waiting"]
}
