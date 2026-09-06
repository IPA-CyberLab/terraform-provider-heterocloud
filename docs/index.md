---
page_title: "Provider: HeteroCloud"
description: |-
  Manage HeteroCloud Flow, Flash, and Syouyu resources.
---

# HeteroCloud Provider

Use a service-account API key to manage service resources inside an existing
HeteroCloud organization and project.

```hcl
provider "heterocloud" {
  # Prefer HETEROCLOUD_API_KEY and HETEROCLOUD_ORGANIZATION_ID.
  endpoint = "https://heterocloud.example.com"
}
```

## Provider arguments

- `endpoint` (optional): API origin. Defaults to
  `https://heterocloud.example.com` or `HETEROCLOUD_ENDPOINT`.
- `api_key` (optional, sensitive): service-account key. Prefer
  `HETEROCLOUD_API_KEY`.
- `organization_id` (optional): organization UUID. Prefer
  `HETEROCLOUD_ORGANIZATION_ID`.
- `allow_insecure_http` (optional): permits HTTP only for a private lab.
- `operation_timeout_seconds` (optional): asynchronous operation timeout,
  between 1 and 7200 seconds. Defaults to 600.
