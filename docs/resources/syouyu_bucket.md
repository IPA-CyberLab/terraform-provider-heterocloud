---
page_title: "heterocloud_syouyu_bucket Resource"
description: |-
  Manages a HeteroCloud Syouyu S3-compatible bucket.
---

# heterocloud_syouyu_bucket

```hcl
resource "heterocloud_syouyu_bucket" "assets" {
  project_id    = var.project_id
  name          = "persistent-assets"
  bucket_name   = "example-persistent-assets"
  quota_bytes   = 30 * 1024 * 1024 * 1024
  quota_objects = 1000000
}
```

`project_id`, `name`, and `bucket_name` are required. `region`, byte and object
quotas, and `metadata_json` are configurable. Import by service UUID:

```sh
terraform import heterocloud_syouyu_bucket.assets SERVICE_UUID
```
