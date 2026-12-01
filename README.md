# Terraform provider for Brimble

Manage Brimble environments, services, databases, buckets, environment variables, domains, volumes, autoscaling, alerts, log drains, database users, networking, rate limits and config files with Terraform.

Resources Terraform creates or imports are marked as managed by infrastructure as code (IaC). Brimble then shows them as read-only in the dashboard and blocks brimble.toml from changing them.

## Configure

```hcl
terraform {
  required_providers {
    brimble = {
      source  = "brimblehq/brimble"
      version = "~> 0.1"
    }
  }
}

provider "brimble" {
  api_key = var.brimble_api_key # or BRIMBLE_API_KEY
  team_id = var.brimble_team_id # optional, or BRIMBLE_TEAM_ID
}
```

The API key needs the `iac.manage` scope, plus the scopes for what you manage: `project.*`, `env.*`, `environment.*`, `storage.*`, `domain.*`, `volume.*`, `autoscaling.*`, `drain.*`, `networking.*` and `ratelimit.*`. The provider checks for `iac.manage` before planning.

`api_url` (or `BRIMBLE_API_URL`) points the provider at another Core API, such as staging.

Full documentation for every resource and data source is on the [Terraform Registry](https://registry.terraform.io/providers/brimblehq/brimble/latest/docs), generated from this repository's `docs/`.

## Resources

| Resource | Notes |
| --- | --- |
| `brimble_environment` | |
| `brimble_service` | From `image` or `repository`. Changes deploy only when they need a new deployment; set `deploy_on_change = false` to save without deploying. Attach a `volume`, or let Brimble create a `persistent_disk` (grows, never shrinks); volume changes always deploy. To swap volumes, remove the block and apply first. Also sets `maintenance`, `preview_deployments`, `preview_branch_pattern`, `cross_environment_access` and `password` (write-only; remove it to turn protection off). Maintenance and password protection need a paid plan, also to turn off. |
| `brimble_volume` | Every attribute replaces the volume. It can't be deleted while a service uses it. |
| `brimble_autoscaling_group` | Shared by services through `autoscaling_group_id`. Changing a group redeploys every service using it; it can't be deleted while one does. |
| `brimble_alert_rule` | At most 10 per service. `channel_ids` only with `channel_mode = "specific_channels"`. Import ID: `service/rule name`. Turn a service's notifications off with `brimble_service.alerting_enabled`. |
| `brimble_log_drain` | `https` or `s3`, at most 2 per workspace. Header values and S3 keys are write-only, so changes made outside Terraform to them aren't detected (header names are). |
| `brimble_log_drain_subscription` | Sends a service's logs to a drain. Import ID: `service/drain name`. |
| `brimble_database_user` | PostgreSQL, MySQL, MariaDB, MongoDB and ClickHouse. `password` is generated when left out; changing it replaces the user. Import ID: `database/username` (password not imported). |
| `brimble_bucket_link` | Writes the bucket's `AWS_*` variables into a service's production environment; don't manage those names with `brimble_env_var`. Import ID: `bucket/service`. |
| `brimble_networking` | One per service. Settings left out keep their values; destroy restores Brimble's defaults. A 503 means Brimble saved the settings but couldn't apply them at the CDN; apply again. Import ID: the service name. |
| `brimble_rate_limits` | One per service. `zones` replaces all zones; destroy clears them. Needs a plan with rate limiting, also to destroy. Import ID: the service name. |
| `brimble_config_file` | At most 20 per service; changes apply on the next deploy. `mount_path` is the full file path. Import ID: `service/file name`. |
| `brimble_database` | `engine` and `version` from the `brimble_database_engines` data source. `connection_string` is sensitive. TLS and PgBouncer can be turned on, not off. |
| `brimble_bucket` | `force_destroy` deletes a bucket that still holds objects. |
| `brimble_bucket_credential` | The secret is only available at creation, so credentials can't be imported. |
| `brimble_env_var` | `PORT` belongs to `brimble_service.port`. Import ID: `service/environment/name`. |
| `brimble_domain` | `dns_records` lists the records to create at your DNS provider. Import ID: the domain name. |

Resources import by the names shown in the dashboard. Service and database names are unique only within an environment, so `web` works when one environment has a service called web, and `staging/web` picks one when several do; the same applies to the service part of any import ID. Names that aren't unique, such as two log drains called `logs`, fail with an error asking for the ID, which is always accepted too.

Data sources: `brimble_regions`, `brimble_storage_regions`, `brimble_database_engines`, `brimble_environment`, `brimble_service`.

A full stack is in [`examples/stack`](examples/stack). Per-resource examples are under [`examples/resources`](examples/resources) and [`examples/data-sources`](examples/data-sources).

## Develop

```sh
go test ./internal/...
```

Tests run the Terraform CLI against an in-memory fake of the Brimble API. CI requires 100% coverage of `internal/...`.

Acceptance tests run against a real workspace and create billable resources for a few minutes. Use a workspace made only for them, on a plan with volumes, autoscaling, alerting, log drains and rate limiting, and a key with the **Full access** preset:

```sh
BRIMBLE_API_KEY=... BRIMBLE_TEAM_ID=... ./scripts/acceptance.sh
```

The script checks the key, runs `TestAcceptanceStack` and `TestAcceptanceProjectSettings`, then runs the sweepers, which delete any `acc-*` and `accps-*` environments (with their services, databases and buckets), volumes, log drains and autoscaling groups a failed run left behind. Set `BRIMBLE_API_URL` to test another Core.

To try a local build, add a `dev_overrides` entry for `brimblehq/brimble` to your Terraform CLI configuration that points at the directory holding the built binary (`go build -o <dir>/terraform-provider-brimble .`).

### Docs

`docs/` is generated from the schema descriptions, `examples/` and `templates/`. After changing any of them, run:

```sh
go tool tfplugindocs generate --provider-name brimble
```

CI fails when `docs/` is out of date.

### Release

Set up signing once with `./scripts/release-signing-key.sh <email>`: it creates the GPG key, keeps its passphrase in your macOS Keychain, sets the `GPG_PRIVATE_KEY` and `PASSPHRASE` secrets with `gh`, and copies the public key for the Registry.

Push a tag such as `v0.1.0` from `main`. The Release workflow builds every platform with GoReleaser, signs the checksums with the GPG key in the `GPG_PRIVATE_KEY` and `PASSPHRASE` secrets, and publishes a GitHub release. The Terraform Registry picks it up from there. Add the version to `CHANGELOG.md` first.
