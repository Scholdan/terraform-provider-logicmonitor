---
layout: "logicmonitor"
page_title: "LogicMonitor: logicmonitor_access_group"
sidebar_current: "docs-logicmonitor-resource-access-group"
description: |-
  Provides a LogicMonitor access group resource. This can be used to create and manage LogicMonitor access groups.
---

# logicmonitor_access_group

Provides a LogicMonitor access group resource (Modules → Access Groups). Modules join an access group with their
`access_group_ids`; roles grant rights on it with `accessgroup.<id>` privileges.

Updates are PATCH requests with only the changed arguments.

## Example Usage
```hcl
resource "logicmonitor_access_group" "ams" {
  name        = "AMS-Access-Group"
  description = "Modules managed by AMS"
}

resource "logicmonitor_eventsource" "example" {
  # ...
  access_group_ids = [1, logicmonitor_access_group.ams.id]
}
```

## Argument Reference

The following arguments are **required**:
* `name` - The name of the access group. Must be unique. (string)

The following arguments are **optional**:
* `description` - The description. (string)
* `tenant_id` - The tenant the access group belongs to. (string)

## Import

Access groups can be imported using their id:

```
$ terraform import logicmonitor_access_group.ams 2
```

or generated with an `import` block and `terraform plan -generate-config-out=generated.tf`.
