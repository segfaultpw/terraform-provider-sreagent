data "sreagent_autonomy_areas" "all" {}

output "paused_areas" {
  value = [for a in data.sreagent_autonomy_areas.all.items : a.area if a.paused]
}
