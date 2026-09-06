---
page_title: "heterocloud_flash_service Resource"
description: |-
  Manages a HeteroCloud Flash gVisor container and its network policy.
---

# heterocloud_flash_service

```hcl
resource "heterocloud_flash_service" "game" {
  project_id = var.project_id
  name       = "game-server"
  image      = "registry.heterocloud.example.com/example/game:latest"

  ports = [{
    name           = "game-udp"
    protocol       = "udp"
    container_port = 7777
  }]

  exposure_type        = "public"
  traffic_mode         = "forwarded"
  allowed_source_cidrs = ["203.0.113.0/24"]

  egress_mode            = "disabled"
  allow_same_organization = false
}
```

`project_id`, `name`, and `image` are required. Flash supports CPU, memory,
image-inclusive ephemeral disk, replicas, TCP/UDP ports, environment,
entrypoint and arguments, and JSON metadata. Omit `service_port` to let the
control plane allocate one.

Ingress policy is configured by `allowed_source_cidrs` and
`denied_source_cidrs`. Outbound policy is configured with `egress_mode`,
`allow_same_organization`, `allowed_destination_cidrs`, and
`denied_destination_cidrs`. Protected HeteroNetwork, Kubernetes, link-local,
loopback, and metadata ranges cannot be enabled through a restricted allowlist.

Import an existing service by service UUID:

```sh
terraform import heterocloud_flash_service.game SERVICE_UUID
```
