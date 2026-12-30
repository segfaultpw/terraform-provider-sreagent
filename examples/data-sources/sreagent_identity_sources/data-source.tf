data "sreagent_identity_sources" "all" {}

output "identity_sources_with_errors" {
  value = [for s in data.sreagent_identity_sources.all.items : s.name if s.last_error != null]
}
