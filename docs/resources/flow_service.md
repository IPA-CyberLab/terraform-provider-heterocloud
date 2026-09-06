---
page_title: "heterocloud_flow_service Resource"
description: |-
  Manages a HeteroCloud Flow real-time communication service.
---

# heterocloud_flow_service

```hcl
resource "heterocloud_flow_service" "conference" {
  project_id       = var.project_id
  name             = "conference"
  max_participants = 100
  max_rooms        = 1000
}
```

`project_id` and `name` are required. `region`, participant and room limits,
per-IP rate limits, and `metadata_json` are configurable. `id`, `state`,
`generation`, `status_json`, `created_at`, and `updated_at` are computed.

Import an existing service by service UUID:

```sh
terraform import heterocloud_flow_service.conference SERVICE_UUID
```
