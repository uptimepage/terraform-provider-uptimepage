# terraform-provider-uptimepage

Terraform provider for [Uptimepage](https://uptimepage.dev/terraform-uptime-monitoring), which does uptime monitoring, status pages and on-call in one product. This provider manages monitors, notification channels, and status pages as code against the `/api/v1` REST API. The [Terraform setup guide](https://uptimepage.dev/docs/terraform) covers tokens, organization scope, imports, and the hosted-service workflow.

## Usage

```hcl
terraform {
  required_providers {
    uptimepage = {
      source = "uptimepage/uptimepage"
    }
  }
}

provider "uptimepage" {
  # endpoint defaults to https://app.uptimepage.dev (the hosted service).
  # Set it for a self-hosted instance, e.g. https://uptime.example.com.
  token = var.uptimepage_token # or set UPTIMEPAGE_TOKEN
  org   = "your-org-slug"      # required for managed resources; or UPTIMEPAGE_ORG
}

resource "uptimepage_notification_channel" "slack" {
  name = "ops slack"
  config = {
    type  = "slack"
    slack = { webhook_url = var.slack_webhook_url }
  }
}

resource "uptimepage_target" "api" {
  name     = "api prod"
  interval = 60
  regions  = ["us-east", "apac-sg"] # omit to take the operator's default set
  check = {
    type = "http"
    http = {
      url             = "https://example.com/healthz"
      expected_status = { kind = "exact", exact = 200 }
    }
  }
  alerts              = [{ channel_id = uptimepage_notification_channel.slack.id }]
  alert_confirmations = 3
}
```

For a copy-ready configuration that connects a monitor to Slack and publishes it on a customer-facing status page, see the [complete hosted example](examples/complete/main.tf).

## Authentication

The provider authenticates with an API token (`Authorization: Bearer sm_live_…`), created from the Uptimepage **API tokens** page (requires a verified email). Supply it via the `token` provider attribute or the `UPTIMEPAGE_TOKEN` environment variable.

Grant the token the **least scope** the provider needs: `targets:write` + `channels:write` covers monitors and channels, and `status_page:write` covers status pages and their components (`write` implies `read`, and the provider deletes only during `terraform destroy` or when a `check.type` change replaces a monitor or a `kind` change replaces an alert source). Add the matching `:delete` scopes if you run either. Status-page writes are **owner-only**, so the token must belong to an org owner (a non-owner member's token gets `403` on page changes). For defence in depth, **bind the token to the org** you manage so a leaked token can't reach your other orgs — a bound token then requires `org` to match it (else `403 ORG_HEADER_MISMATCH`).

API tokens are user-scoped, so every managed-resource request must also name an organization — set `org` (the org **slug**) on the provider, or the `UPTIMEPAGE_ORG` environment variable. It is sent as the `X-Uptimepage-Org` header; without it the API returns `400 ORG_REQUIRED`. Find your slug at `GET /api/v1/orgs` or in the dashboard URL.

## Resources & data sources

| Name | Kind | Notes |
|------|------|-------|
| `uptimepage_target` | resource | Monitors. Check types: `http`, `tcp`, `ping`, `heartbeat`, `tls_cert`, `domain_expiry`, `dns`, `flow`, `manual`. The type is fixed after creation: changing it replaces the monitor. |
| `uptimepage_notification_channel` | resource | `webhook`, `slack`, `telegram`, `discord`, `msteams`, `google_chat`, `mattermost`, `email`, `pagerduty`, `ntfy`, `gotify`, `pushover`, `whatsapp`, `sms`. |
| `uptimepage_status_page` | resource | A status page: slug, branding, theme, and who can open it. Owner-only. |
| `uptimepage_status_page_component` | resource | Curates one monitor onto a page, with per-page overrides. On a section member it manages only the member's settings. |
| `uptimepage_monitor_group` | resource | A monitor group: a label, or with `alert_as_one` one incident and one page for all its monitors, down by a rule (`down_rule`, `down_count`). Monitors join with `group_id`. |
| `uptimepage_status_page_section` | resource | Shows a monitor group on a page as a live section that follows the group's members, as rows, one card that opens, or the card alone (`member_display`). Owner-only. |
| `uptimepage_alert_source` | resource | A URL that Prometheus Alertmanager, Grafana, Datadog or a script posts alerts to. A firing alert opens an incident; the tool's recovery closes it. The kind is fixed: changing it replaces the source and its URL. |
| `uptimepage_target` | data source | Look up a target by id. |
| `uptimepage_heartbeat` | data source | The URL a heartbeat job reports to. Sensitive: holding it is enough to report the job healthy or failed. |
| `uptimepage_regions` | data source | The probe regions this instance serves, with `ids` ready to feed a target's `regions`. |
| `uptimepage_monitor_group` | data source | Look up a monitor group by name. |

On-call schedules and escalation policies are managed in the app or over the REST API, not by this provider. While an escalation policy applies to a monitor, its own or the organization default, the policy pages its levels instead of the monitor's own channels (its `alerts`, plus channels routed to it by tag). Those channels still receive monitoring-stopped notices. To keep a monitor's routing under an organization default, bind the monitor directly to a policy whose first level pages those channels. A policy bound to a monitor stays bound when Terraform updates the monitor in place, and is dropped when a new `check.type` replaces the monitor, so bind the new one again.

Full reference under [`docs/`](docs/), generated from the schema.

## Monitor groups

A monitor joins a group with `group_id = uptimepage_monitor_group.<name>.id`, or by name with `group_name`, which creates a label group when no group has that name. The two conflict. While a group alerts as one, its own `alerts`, reminder and tags page for its members' failures, and the members' `alerts`, `renotify_interval_secs` and `tags` stay as written in their `.tf`: the server keeps them for when the monitor leaves the group, so a plan shows no drift. A group has no escalation attribute, as monitors have none. A group that already exists, made in the app or by `group_name`, is imported (`terraform import uptimepage_monitor_group.dns <id>`, the id being the last part of its settings page URL); declaring it fresh is refused with `409 GROUP_NAME_TAKEN`.

A group has a rule for when it is down: `down_rule = "count"` with `down_count` members failing (1, any member, by default) or `down_rule = "all"`. The rule decides the group's state in the app and on status pages, where a member failing below it makes the group degraded, not down. While the group alerts as one it also decides the alert: a member failing below the rule pages nobody, and with `below_rule_notice`, on by default, the group's channels get a notice. A change of the rule applies at once on the server: while the group alerts as one, an apply that sets a rule the members failing now already meet opens the group incident and alerts, and one they no longer meet closes it. Leave `down_rule`, `down_count` or `below_rule_notice` out and it stays as set in the app; removing one from the configuration keeps the value it set. They need a server with group rules.

`uptimepage_status_page_section` shows a group on a status page. `member_display` picks how its members show: `shown` (a row each, the default), `collapsed` (one card a reader can open) or `hidden` (the card alone, with the members never named on the page). Leave it out to choose it in the page editor. Its members come and go with the group, so they need no `uptimepage_status_page_component` of their own; add one only to set a member's public name, description or order. It adopts the row the section made, and destroying it clears those settings and leaves the monitor on the page. Group writes need `targets:write` (and `targets:delete` to destroy one); sections, like the rest of a status page, need an owner's `status_page:write`.

## Alert sources

`uptimepage_alert_source` gives a tool that already watches your systems a URL to page through: `ingest_url` (sensitive) carries the token in its path, and `ingest_token` is the same token for a tool that sends it as `Authorization: Bearer`. Pass either into the tool's own configuration. A source pages its `escalation_policy_id`, else the organization default policy, else its `alerts` channels, and the API refuses one that would page nobody (`422 ALERT_SOURCE_NO_ROUTE`). Leaving `escalation_policy_id` out lets you bind the policy in the app; binding it from Terraform needs an organization owner's token with `oncall:write`. `alerts` belongs to Terraform, as on a monitor, so a channel bound in the app is removed on the next apply. A new `kind` replaces the source: its URL stops at once and the incidents it holds open are resolved. `enabled = false` pauses it. `grouping` can change only while the source holds no open incident. A `grafana` source can sign: set `signing_secret_wo` with `signing_secret_wo_version` on Terraform 1.11 and later, or `signing_secret`, which is kept in state. Leaving the secret out leaves it to the app, and a secret removed in the app is sent again on the next apply. Writes need `alert_sources:write`, and destroy or a `kind` change, which replaces the source and its URL, `alert_sources:delete`. The organization needs a plan with alert sources. The API never returns the secret, so one replaced in the app is not detected.

## Regions

`uptimepage_target.regions` selects which regions a monitor probes from, as operator-defined slugs (e.g. `us-east`, `apac-sg`). It is **optional + computed**:

- **Omit it** and the server assigns its default set on create, which is not necessarily every region: an operator can publish a vantage point without ticking it by default. That set is read back into state, so there is no perpetual diff — but a monitor that needs a region outside the defaults has to name it.
- **Set it** to pin an exact set; the set is replaced wholesale on each change. At least one region is required (an empty set is rejected at plan time), and unknown or disabled region ids surface the API's `REGION_INVALID` error.

The `uptimepage_regions` data source lists what the instance actually serves, so a config need not hard-code slugs that a self-hosted install may not have:

```hcl
data "uptimepage_regions" "all" {}

resource "uptimepage_target" "everywhere" {
  # ...
  regions = data.uptimepage_regions.all.ids
}
```

Every region is still capped by the plan, so `ids` on a fleet larger than the cap fails the apply with the API's quota error rather than silently trimming.

Regions are managed through a target sub-resource (`/api/v1/targets/{id}/regions`); reading needs the `targets:read` scope and writing needs `targets:write` — both already covered by the `targets:write` scope the provider uses. The catalog endpoint the data source reads needs `targets:read` as well.

## Managed-by badge

The provider identifies itself on every request (a `terraform-provider-uptimepage` User-Agent), so Uptimepage knows which resources Terraform manages. Those monitors and channels show a `terraform` chip in the web UI, with a banner on the monitor detail page.

It's informational — the UI doesn't lock the resource. But editing a managed resource in the UI flips its badge and **the change is overwritten on the next `terraform apply`**, since your configuration stays the source of truth. Make changes in Terraform, not the UI.

## Secrets

The API returns secret fields redacted (`***`) on read, so the provider keeps the value from your configuration/state and **cannot detect out-of-band changes** to them. Rotating such a secret means changing it in your configuration. Affected fields:

- `uptimepage_target` → `check.http.basic_auth`, `check.http.bearer_token`
- `uptimepage_notification_channel` → `config.webhook.url`, `config.webhook.headers`, `config.slack.webhook_url`, `config.telegram.bot_token`

On `terraform import`, these land empty — set them in configuration afterwards.

### Write-only arguments (Terraform 1.11+)

The target check secrets also come as [write-only arguments](https://developer.hashicorp.com/terraform/language/resources/ephemeral#write-only-arguments), which are sent to the API on apply but never persisted to state or plan:

- `check.http.basic_auth.password_wo` + `password_wo_version`
- `check.http.bearer_token_wo` + `bearer_token_wo_version`

A status page's shared password exists only in write-only form, since the API stores a hash and never returns it:

- `uptimepage_status_page` → `access.password.value_wo` + `value_wo_version`

It is sent on create, when `value_wo_version` first appears, and whenever it changes, and each send is a new password that signs out every device that used the old one. When adopting a page whose password was set in the console, leave `value_wo` out to keep it.

Because the value never touches state, Terraform cannot diff it — bump the paired `*_wo_version` to rotate the secret. Forgetting the bump is silent: apply succeeds with no diff and the new value is not sent. The classic in-state attributes remain available for older Terraform; setting both variants of the same secret is a validation error.

## Development

```sh
make check   # gofmt + vet + build + unit tests
```

Requires Go 1.26+.

Regenerate docs after a schema change:

```sh
go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-name uptimepage
```

Acceptance tests hit a real API and are gated on a token:

```sh
TF_ACC=1 UPTIMEPAGE_TOKEN=sm_live_… go test ./internal/provider -run TestAcc -timeout 20m
```

## Releasing

Tags matching `v*` trigger the `release` workflow, which builds signed archives with GoReleaser and publishes a GitHub release the Terraform Registry consumes. Requires the repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`, and the corresponding public key registered with the Terraform Registry.

## Compatibility

| Provider | Terraform | Protocol |
|----------|-----------|----------|
| 0.x | >= 1.0 | 6 |

## License

TBD.
