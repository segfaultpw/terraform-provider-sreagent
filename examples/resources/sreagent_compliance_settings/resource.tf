resource "sreagent_compliance_settings" "this" {
  frameworks         = ["soc2", "iso27001_2022"]
  reminder_lead_days = 30
}
