resource "sreagent_dependency_settings" "this" {
  reading          = "all"
  repositories_off = ["acme/archive"]
  github_alerts    = true
}
