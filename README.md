# terraform-provider-logicmonitor (scholdan/logicmonitor)

LogicMonitor's Terraform provider (`logicmonitor/logicmonitor`) with our changes, published as
[`scholdan/logicmonitor`](https://registry.terraform.io/providers/Scholdan/logicmonitor). It has every upstream resource
and data source (docs in `website/docs`). These five are rewritten on the Terraform Plugin Framework
(`internal/provider`); the rest is the upstream SDKv2 code (`logicmonitor/`), served from the same binary through
terraform-plugin-mux (protocol 6):

| Resource | Import id |
| --- | --- |
| `logicmonitor_datasource` | datasource id |
| `logicmonitor_datasource_graph` | `<datasource id>/<graph id>` |
| `logicmonitor_datasource_overview_graph` | `<datasource id>/<graph id>` |
| `logicmonitor_propertysource` | propertysource id |
| `logicmonitor_eventsource` | eventsource id |

Resource types, attribute names and state are the same as in v2 (branch `datasource-lossless`), so v2 state loads
unchanged. For the five:

- Optional attributes can be left out: an omitted attribute is its empty value (`""`, `0`, `false`, `[]`), or keeps
  what LogicMonitor set where LogicMonitor has a default. `terraform plan -generate-config-out` writes only the
  attributes that differ from that.
- Updates send only the changed fields (PATCH). Datapoints are matched by name, so they keep their ids and history.
- An update that would send back a value the API masks (`********`) or one the provider does not model is refused at
  plan time.
- A script that differs only in its trailing newline, or tags in another order, show no change.

```hcl
provider "logicmonitor" {
  company      = "mycompany"
  bearer_token = var.lm_token  # or LM_BEARER_TOKEN; or api_id/api_key (LM_API_ID/LM_API_KEY) for LMv1
}
```

`LM_CHANGE_REASON` is sent with every DataSource update and shows in its Local History (instead of "Updated directly
by User").

`TF_LOG=DEBUG` logs every API request (method, URL, status, body; never headers).

## Develop

```bash
go test ./...                       # unit tests (both parts)
TF_ACC=1 LM_ACC_COMPANY=<sandbox> LM_BEARER_TOKEN=... go test ./internal/provider -run TestAcc -v   # creates and deletes ZZ_tf_acc_* modules
go build -o ~/bin/tf-dev/terraform-provider-logicmonitor .
```

Try a build with a CLI config (`TF_CLI_CONFIG_FILE`) holding
`provider_installation { dev_overrides { "scholdan/logicmonitor" = "<dir of the binary>" } direct {} }`.

## Release

Push a tag `v<version>` (`v3.1.0`, or a pre-release `v3.1.0-rc.1`). `.github/workflows/release.yml` builds with
GoReleaser, signs the checksums with the GPG key in the repository secrets and creates the GitHub release; the
Registry picks it up within minutes.
