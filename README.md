# terraform-provider-sreagent
Terraform and OpenTofu provider for SRE Agent (sreagent.app): manage alert routes, outbound paging, synthetic checks, SLOs and the rest of an organization's configuration as code.

```terraform
terraform {
  required_providers {
    sreagent = {
      source = "segfaultpw/sreagent"
    }
  }
}

provider "sreagent" {
  organization = "acme" # the API key comes from SREAGENT_API_KEY
}

resource "sreagent_alert_route" "checkout" {
  service = "checkout"
  target  = "#checkout-alerts"
}
```

The provider is published on the Terraform Registry as `segfaultpw/sreagent` (OpenTofu reads it from the same
address). The documentation lives in [docs/](docs/index.md), generated from [templates/](templates) and
[examples/](examples) by `go generate ./...`.

## Platform releases

Most of the provider works against any platform that serves the configuration API. These parts need a release:

| Part | Platform release |
| --- | --- |
| `sreagent_repository_defaults`, `data.sreagent_repository_defaults` | v0.477.0 |
| `follows_default`, `set_here` and `following` on `sreagent_repo_setting` | v0.482.0 |
| `data.sreagent_effective_repo_settings` | v0.477.0 |
| `data.sreagent_code_detection_settings` | v0.475.0 |
| `sreagent_security_sla_policy`, `data.sreagent_security_sla_policy` | v0.476.3 |
| `sreagent_security_digest_settings`, `sreagent_security_notification_rule`, and their data sources | v0.476.4 |
| `sreagent_security_code_classes`, `data.sreagent_security_code_classes` | v0.476.6 |
| `sreagent_secret_allow_rule`, `data.sreagent_secret_allow_rules` | v0.477.0 |
| `data.sreagent_alert_follow_up_settings` | v0.489.0 |
| `language` on `sreagent_organization_settings` | v0.493.0 |
| `slack_thread_events_off` on `sreagent_organization_settings` | v0.494.0 |
| `data.sreagent_alert_informative_kinds` | v0.495.0 |
| `auto_merge` (and `confirm`) on `sreagent_repo_setting`, `auto_merge` on `sreagent_repository_defaults`, `auto_merge_requires_verification` on `sreagent_github_settings` | v0.496.0 |
| `reaction_quick_row` on `sreagent_organization_settings` | v0.500.0 |
| `board_tile_reactions` on `sreagent_organization_settings` | v0.502.0 |
| `data.sreagent_fix_runner_health` | v0.503.0 |
| `looking_window_hours` and `reaction_meanings_off` on `sreagent_organization_settings` | v0.506.0 |
| `tell_author` in `reaction_meanings_off` on `sreagent_organization_settings` | v0.510.0 |
| `telemetry_checks_enabled`, `telemetry_model_enabled` on `data.sreagent_alert_follow_up_settings` | v0.511.0 |
| `board_column_emoji` on `sreagent_organization_settings` | v0.512.0 |
| `informative_learning_enabled` on `data.sreagent_alert_follow_up_settings` | v0.513.0 |
| `answer_feedback` in `reaction_meanings_off` on `sreagent_organization_settings` | v0.514.0 |
| `slack_reaction_sync` and `slack_reaction_counts` on `sreagent_organization_settings` | v0.517.0 |
| `card_event_kinds` and `card_event_text` on `sreagent_outbound_config` | v0.522.0 |
| `data.sreagent_ticket_templates`, `data.sreagent_ticket_schedules` | v0.523.0 |
| `data.sreagent_lead_agent_settings` | v0.524.0 |
| `data.sreagent_board_rules` | v0.525.0 |
| `board_summary_model_enabled` on `sreagent_organization_settings` | v0.529.0 |
| `good_events_query`, `total_events_query`, `threshold_good` and `unit` on `sreagent_sli` | v0.529.3 |
| `sreagent_github_account`, `sreagent_github_child_access`, their data sources, and `account` on `data.sreagent_effective_repo_settings` | v0.538.0 |
| `data.sreagent_cloud_budget` | v0.543.0 |
| `slack_thread_link_scope` on `sreagent_organization_settings` | v0.555.0 |
| `webhook_verification`, `webhook_sns_topic_arns` and `slack_command_readers` on `sreagent_organization_settings` | v0.556.0 |
| `apply_explained_alerts` on `sreagent_organization_settings` | v0.558.0 |
| `sreagent_autonomy_area`, `data.sreagent_autonomy_areas` | v0.565.0 |
| `data.sreagent_autonomy_choices` | v0.568.0 |
| `sreagent_compliance_settings`, `sreagent_dependency_settings`, and their data sources | v0.576.0 |
| `data.sreagent_identity_sources` | v0.579.0 |
| `sreagent_security_fix_settings`, `data.sreagent_security_fix_settings` | v0.582.0 |
| `data.sreagent_recommended_setup` | v0.584.0 |

The security resources need nothing newer than the release that first served each (0.3.0 changes the provider and the
platform's published API document, not what a platform serves). They also need the infrastructure suite in the
organization's plan, besides the configuration API's advanced integrations: without it every read and write answers 403
and the plan fails with the platform's sentence and the ways to stop managing the resource.

On a platform from before a part, the provider says which release the part needs; nothing else is affected.

## How it works

The provider talks to the platform's configuration API (`/api/v1/config`), the same door the app's MCP tools use.
One generic resource and data source (`internal/engine`) read a declarative spec per API resource
(`internal/specs`). `internal/contract` holds every spec to the API's OpenAPI document, vendored from
sre-agent's committed snapshot; a daily job compares production's document with it by shape (a reworded
description is not drift) and re-vendors it when anything differs, failing only when the tests do not pass against it.

## Development

Needs Go (the version in `go.mod`) and Terraform 1.12 or later on `PATH`.

```shell
gofmt -l .                 # prints nothing
golangci-lint run ./...    # 0 issues
go test ./...              # unit tests, against an in-memory fake of the API
go generate ./...          # regenerates docs/
terraform fmt -check -recursive examples
```

The CI workflow runs the same checks on Terraform 1.12.2 (the supported floor) and the latest release.

Acceptance tests run against a throwaway local stack, never production:

```shell
./acceptance/seed.sh > /tmp/tf-acc.env   # starts Postgres and the pinned sre-agent image, seeds an organization
set -a; . /tmp/tf-acc.env; set +a
TF_ACC=1 go test ./internal/provider/ -run TestAcc -timeout 60m
docker compose -f acceptance/docker-compose.yml down -v
```

`acceptance/IMAGE` holds the short commit SHA (one line, no tag prefix, for example `8f621a6`) of the sre-agent image the
stack runs, pulled from `ghcr.io/segfaultpw/sre-agent`. Set it to the tag production serves when a release is cut, so the
acceptance run exercises the platform the provider ships against. The platform's release commits (`chore: release vX`) build no image, so use the short SHA of the last commit before
the release commit, and check it exists with `docker buildx imagetools inspect ghcr.io/segfaultpw/sre-agent:<sha>`.

## Releasing

A release is cut by pushing to `main`: the Release workflow runs after CI is green, computes the version from the
conventional commit subjects since the last tag, tags it, signs the checksums and publishes. Nothing is tagged by hand.

| Commits since the last tag | Before 1.0.0 | From 1.0.0 |
| --- | --- | --- |
| a breaking change (`!` before the colon, or a footer line that starts `BREAKING CHANGE:`) | minor | major |
| a `feat` | minor | minor |
| a `fix` | patch | patch |
| only `docs`, `ci`, `test`, `chore` or `refactor` | no release | no release |

Before 1.0.0 a feature bumps the minor version and a fix the patch version, so a release that adds a resource is 0.3.0,
not 0.2.1. Everything not releasable accumulates into the next release that is.

The rule lives in `scripts/release-version.sh`, which the workflow calls and `internal/release` tests against throwaway
git histories (`go test ./internal/release`). `scripts/release-version.sh compute` prints the version the commits call
for, or `none`; run it from the repository root to see what a push would release.

The changelog is the gate: a releasable push whose computed version has no `## [x.y.z]` section in `CHANGELOG.md` fails
the workflow instead of tagging (`scripts/release-version.sh require-changelog vX.Y.Z`). Write the section in the same
push as the first releasable commit, listing every breaking change under `BREAKING CHANGES:` with its upgrade step.
