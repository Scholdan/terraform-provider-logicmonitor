# terraform-provider-logicmonitor (scholdan/logicmonitor)

A small Terraform provider for LogicMonitor modules, published as
[`scholdan/logicmonitor`](https://registry.terraform.io/providers/Scholdan/logicmonitor). v3 is a rewrite on the
Terraform Plugin Framework (protocol 6) of the fork of `logicmonitor/logicmonitor`; v2 (SDKv2, branch
`datasource-lossless`) has every upstream resource, v3 only these:

| Resource | Import id |
| --- | --- |
| `logicmonitor_datasource` | datasource id |
| `logicmonitor_datasource_graph` | `<datasource id>/<graph id>` |
| `logicmonitor_datasource_overview_graph` | `<datasource id>/<graph id>` |
| `logicmonitor_propertysource` | propertysource id |
| `logicmonitor_eventsource` | eventsource id |

Resource types, attribute names and state are the same as in v2, so v2 state loads unchanged.

- Optional attributes can be left out: an omitted attribute is its empty value (`""`, `0`, `false`, `[]`), or keeps
  what LogicMonitor set where LogicMonitor has a default. `terraform plan -generate-config-out` writes only the
  attributes that differ from that.
- Updates send only the changed fields (PATCH). Datapoints are matched by name, so they keep their ids and history.
- An update that would send back a value the API masks (`********`) or one the provider does not model is refused at
  plan time.
- A script that differs only in its trailing newline, or tags in another order, show no change.

```hcl
provider "logicmonitor" {
  company      = "mycompany"   # or LM_COMPANY
  bearer_token = var.lm_token  # or LM_BEARER_TOKEN; or api_id/api_key (LM_API_ID/LM_API_KEY) for LMv1
}
```

`TF_LOG=DEBUG` logs every API request (method, URL, status, body; never headers).

## Develop

```bash
go test ./...                       # unit tests
TF_ACC=1 LM_ACC_COMPANY=<sandbox> LM_BEARER_TOKEN=... go test ./internal/provider -run TestAcc -v   # creates and deletes ZZ_tf_acc_* modules
go build -o ~/bin/tf-dev/terraform-provider-logicmonitor .
```

Try a build with a CLI config (`TF_CLI_CONFIG_FILE`) holding
`provider_installation { dev_overrides { "scholdan/logicmonitor" = "<dir of the binary>" } direct {} }`.

## Release

Push a tag `v<version>` (`v3.1.0`, or a pre-release `v3.1.0-rc.1`). `.github/workflows/release.yml` builds with
GoReleaser, signs the checksums with the GPG key in the repository secrets and creates the GitHub release; the
Registry picks it up within minutes.
