resource "sreagent_security_fix_settings" "this" {
  pull_requests    = true
  cards            = true
  repositories_off = ["acme/sandbox"]
}
