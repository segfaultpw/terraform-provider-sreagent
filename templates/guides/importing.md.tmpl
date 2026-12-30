---
page_title: "Importing existing configuration"
subcategory: ""
description: |-
  Bring rows created in the app under Terraform with import blocks.
---

# Importing existing configuration

Every resource imports, either with `terraform import` or with an
[`import` block](https://developer.hashicorp.com/terraform/language/import) (Terraform 1.5 and later), which
`terraform plan -generate-config-out=generated.tf` can turn into configuration.

## Import IDs

| Resource | ID | Example |
| --- | --- | --- |
| Collections (alert routes, SLOs, teams and the rest) | the row's id | `00000000-0000-0000-0000-000000000000` |
| `sreagent_ticket_integration`, `sreagent_ticket_import_rule` | the provider | `jira` |
| Singletons (`sreagent_organization_settings` and the other settings) | the resource's own name | `organization_settings` |
| `sreagent_security_sla_policy`, `sreagent_security_digest_settings`, `sreagent_security_code_classes` | the resource's own name | `security_sla_policy` |
| `sreagent_compliance_settings`, `sreagent_dependency_settings`, `sreagent_security_fix_settings` | the resource's own name | `compliance_settings` |
| `sreagent_autonomy_area` | the area's key | `finops` |
| `sreagent_security_notification_rule`, `sreagent_secret_allow_rule` | the row's id | `00000000-0000-0000-0000-000000000000` |
| `sreagent_service_binding` | the service, plus `?environment=<name>` when the environment is not the default, each part escaped as in a URL | `checkout?environment=prod` |
| `sreagent_github_account` | the account's login | `acme-labs` |
| `sreagent_github_child_access` | the child organization's id or name, plus `?account=<login>` (the same shape as a service binding; the account may be left out while the organization has one connected account) | `acme-labs?account=acme` |

A collection's id is on the row's page in the app and in its list data source:

```terraform
data "sreagent_alert_routes" "all" {}

output "alert_route_ids" {
  value = { for r in data.sreagent_alert_routes.all.items : r.service => r.id }
}
```

## Import blocks

```terraform
import {
  to = sreagent_alert_route.checkout
  id = "00000000-0000-0000-0000-000000000000"
}

import {
  to = sreagent_organization_settings.this
  id = "organization_settings"
}
```

## Resource identity

Every resource also carries a [resource identity](https://developer.hashicorp.com/terraform/language/import)
(Terraform 1.12 and later). A service binding is easiest to import by its two parts:

```terraform
import {
  to = sreagent_service_binding.checkout_prod
  identity = {
    service     = "checkout"
    environment = "prod"
  }
}
```

## Repository settings that follow the organization default

A `sreagent_repo_setting` holds only the settings it sets itself; the rest follow the organization's repository
defaults. `set_here` lists the settings a row holds and `following` the ones it does not.

- An imported row that follows a setting plans nothing for it: leave the setting out of the configuration, or
  name it in `follows_default` (the exported file does). `follows_default` is never stored, so an import has
  nothing to plan for it, and it changes something only for a setting the row holds.
- A followed `draft_prs` reads null, so a configuration that leaves it out is already satisfied. Read
  `data.sreagent_effective_repo_settings` for the value a repository actually runs with.
- For `fix_runner`, `platform_fallback`, `auto_dispatch`, `check_network`, `allow_ci_config` and `auto_merge`, a setting the
  configuration states with the value the row already reads is not written, so restating what a row follows does
  not pin it. That holds while the default does not move: a stated value is kept, so after the default changes the
  next apply writes the stated value and the row holds it. Remove a stated value that should follow the default, or
  name it in `follows_default`. The preview of a change to `sreagent_repository_defaults` cannot see the blocks
  that would pin their rows back.
- `draft_prs` is the exception: leaving it out of a block whose row holds a value (an imported row, or one set in
  the app) plans a change to null, which puts the row back on the default, and stating it writes it even with the
  value the row follows. The exported file writes `draft_prs` only for a row that holds it.
- `fix_runner`, `platform_fallback` and `auto_dispatch` belong to the whole repository: a write or a reset of
  one reaches every row of the repository, and the plan warns. State them on the all-branches block only, and
  leave them out of the other blocks of the repository. Two blocks that both change one in a single apply need a
  second apply: the first write changes the version of the other row, and the second write is refused (412).

```terraform
resource "sreagent_repo_setting" "web" {
  repo            = "acme/web"
  fix_runner      = "self_hosted"
  follows_default = ["platform_fallback", "auto_dispatch", "draft_prs", "check_network", "allow_ci_config", "auto_merge"]
}
```

`auto_merge` makes a fix pull request merge by itself once the checks its branch requires pass, so turning it on needs
`confirm = ["auto_merge"]` for the apply that turns it on. An imported row that already reads it on needs nothing, and
the exported file never writes `confirm`. Leave `confirm` out afterwards: a confirmation left in the configuration also
confirms every later apply that turns auto-merge on again.

## The organization's repository defaults

`sreagent_repository_defaults` imports with the ID `repository_defaults`. A child organization that follows its
parent's defaults has no row of its own, so there is nothing to import: the import fails and says why. Declaring
the resource instead gives the child its own defaults for every setting and stops it following the parent (the
plan says so and lists what moves). Destroying the resource hands the child back to the parent and is planned like
a change: the destroy plan lists what moves, and if the parent's defaults turn CI configuration, network access or auto-merge
on, it fails until `confirm_on_destroy` holds the confirmation (set it, apply, then destroy).

## GitHub accounts and what a child may use of them

`sreagent_github_account` and `sreagent_github_child_access` manage rows the platform has no door to create or delete:
a GitHub account is connected on the Integrations page, and a child organization is linked under its parent by a
platform administrator. So both adopt an existing row, whether the block is imported or not: creating the resource reads
the row, judges the block against what it holds and writes only the difference, and a setting the block leaves out is
left as it is. A block for an account or a child that does not exist fails and says where to connect or link it, and
destroying either resource leaves the row where it is, with a warning, and changes nothing on the platform.

- **`sreagent_github_account` imports by the account's login**, as the Integrations page shows it (a block that writes the login in another case is the same account and plans no replacement). A GitHub account that is
  renamed changes its login, so edit the block to the new login and import it again. The organization's managed account (the one
  connected longest) belongs to `sreagent_github_settings`; a block for it fights that resource, and the plan warns. That account can change: it is the oldest account connected, so when it is disconnected the next oldest becomes the managed one, and the two resources then overlap on a different row. The plan warns on the `sreagent_github_account` block of the account that has just become the managed one; manage it with `sreagent_github_settings` and remove that block.
- **`sreagent_github_child_access` imports as `<child id or name>?account=<login>`**, in the parent organization. Prefer the child's id, and write the import id the way the block writes `child_organization` and `account`: the platform names a child by its id or its name, and the provider takes a changed address for the same row only when it equals the row's id (the child's id exactly, the login in any case). A block that names the same child another way (its name where the import used its id, the name in another case, or the installation number for the login) is shown as a replacement. The replacement changes nothing on the platform: destroy leaves the old row in place, and the same row is adopted again and only what the block states is written (a grant that did not change sends nothing). A name is never taken for the same row, because organization names are not unique; a name two children share is refused by the platform, so use the id. Only another case of the account's login is the same row (one in-place update that sends nothing). A change that
  takes repositories away from a child is previewed at plan time and applied against the plan's fingerprint; a change
  that takes nothing away is applied at once. Importing writes nothing, so import first to review a change as a plan.
- **`context_repo_shared` belongs to the child, not to the account.** The platform holds one value for each child, so
  state it on one block of the child only.

```terraform
import {
  to = sreagent_github_account.acme_labs
  id = "acme-labs"
}

import {
  to = sreagent_github_child_access.acme_labs_acme
  id = "acme-labs?account=acme"
}
```

## The organization's Slack thread settings

`sreagent_organization_settings` imports with the ID `organization_settings`. `language`, `slack_thread_events_off` and
`reaction_quick_row` are read into state like the rest: an empty `slack_thread_events_off` or `reaction_quick_row`
(`[]`) is the platform's default (every event posted, SRE Agent's twelve quick reactions). The platform stores the
fully qualified form of each emoji in `reaction_quick_row`, and the provider treats a spelling that differs only by the
presentation selector (U+FE0E, U+FE0F) as the same emoji, so either spelling plans nothing after an import. Write the
emoji itself, never a Slack name such as `:tada:`: the platform stores the emoji the name stands for, which would plan a
change on every run, so the plan refuses it.

## The security settings and rules

The security SLA policy, the digest, the code classes, the notification rules and the secret allow rules are managed by
`sreagent_security_sla_policy`, `sreagent_security_digest_settings`, `sreagent_security_code_classes`,
`sreagent_security_notification_rule` and `sreagent_secret_allow_rule`. They need the infrastructure suite in the plan.
Their data sources are unchanged, and each id they answer is the id to import. Once the platform's export names provider
0.3.0 as its floor, the exported file writes all five; until then it does not, and a platform that has not been updated
keeps its older floor.

- **Two nulls are values.** An SLA with no days for a severity, and a digest with no Slack channel, are stored as null
  on the platform. The resources write them as `0` (days) and `""` (channel) and send null for them; the data sources
  keep reading null. An imported singleton that holds one plans nothing once the configuration says `info_days = 0` or
  `slack_channel = ""`, and a configuration that leaves the attribute out leaves it as it is.
- **A singleton attribute left out is left as it is.** This holds for the three settings, so importing one and stating
  only the attributes you care about changes nothing else. Destroying one leaves the settings in place, with a warning
  that says what stays in force. A block you do not import adopts the settings the organization has: the plan reads them
  and warns what the apply will change (classes unmarked, SLA days moved, digest fields), so import first to review the
  change as a plan.
- **A notification rule takes the platform's defaults for what it leaves out.** That includes `page` (false) and
  `events` (`new_finding`), so removing `page = true` stops paging. The rule the platform seeds, Critical and high
  findings, has four events (`new_finding`, `sla_breached`, `acceptance_expired`, `fix_verified`); state every field of it
  to import it without a change. Destroying a rule deletes it, the seeded one included, and the platform never creates it
  again.
- **The code classes are a set.** The order does not matter, the platform stores them sorted, and `[]` unmarks them all.
- **An allow rule cannot be edited.** Any change replaces it. The repository is stored in lower case and the end time
  with microseconds; neither is a change. Removing `repository`, `detector_type` or `expires_at` replaces the rule with a
  wider or longer lived one, and the plan warns what widens. A rule whose end has passed imports without a change, but
  editing any other field of it fails the plan, because the replacement would end in the past: set a later `expires_at`
  or remove the block. For a rule that has ended and is left as it is, the plan warns that it covers nothing.

```terraform
import {
  to = sreagent_security_sla_policy.this
  id = "security_sla_policy"
}

import {
  to = sreagent_secret_allow_rule.fixtures
  id = "00000000-0000-0000-0000-000000000000"
}
```

## Arguments the platform never answers

`sreagent_alert_mute`'s `duration_minutes` is sent when the mute is created and never read back (the platform
answers only `ends_at`). An imported mute therefore holds no `duration_minutes`, and a configuration that sets
it plans a replacement. Leave it out of an imported mute's configuration to keep the mute as it is.

## Secrets after an import

Nobody can read a secret back, so an imported resource holds no `<name>_wo_version`. Leave the write-only
argument out of the configuration to keep the stored secret, or add it with a version to replace it. See the
[secrets guide](secrets.md).
