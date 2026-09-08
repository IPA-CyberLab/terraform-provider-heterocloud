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

## Autoscaling and Load Balancers

```hcl
resource "heterocloud_flash_service" "web" {
  project_id = var.project_id
  name       = "web"
  image      = "nginx:stable"
  replicas   = 2

  autoscaling = {
    min_replicas                      = 2
    max_replicas                      = 8
    target_cpu_utilization_percent    = 60
    target_memory_utilization_percent = 75
  }

  exposure_type = "public"
  traffic_mode  = "forwarded"
  endpoint_mode = "load_balancer"

  ports = [{
    name           = "http"
    protocol       = "tcp"
    container_port = 80
  }]
}
```

`autoscaling` is optional; omit it or set it to `null` for fixed replicas.
When present, `min_replicas` and `max_replicas` are required. The minimum
must be at least 1 and the maximum must be at least the minimum. `replicas`
(default 1) must fall within those bounds. At least one of
`target_cpu_utilization_percent` or `target_memory_utilization_percent`
is required, and each supplied target must be an integer from 1 through 100.
CPU-only, memory-only, and combined targets are supported.

The flat Terraform attribute `endpoint_mode` maps to `exposure.endpoint_mode`
in the API JSON. It defaults to `ip`; other values are `load_balancer` and `web`,
both of which require `exposure_type = "public"` and `traffic_mode = "forwarded"`
(both defaults). Autoscaling can also be used with `endpoint_mode = "ip"`.
Imports and refreshes retain autoscaling settings and endpoint mode. Older
API specifications without endpoint mode normalize to `ip`, and absent or
null autoscaling normalizes to Terraform `null`.

## Web Endpoints

`endpoint_mode = "web"` exposes an HTTPS hostname without a user-facing port:
clients use `https://<hostname>` without a `:port` suffix. Web mode requires
public, forwarded exposure and exactly one port with `protocol = "tcp"`.
UDP, multiple ports, and missing ports are rejected. `container_port` specifies
the backend target, not a port to append to the HTTPS URL. Omit `service_port`
in web configurations; any control-plane service-port allocation is not the
user-facing HTTPS port. The control plane supplies endpoint details through
the resource's computed `status_json`.

Web mode does not support source CIDR filtering. Both `allowed_source_cidrs`
and `denied_source_cidrs` must be omitted, `null`, or empty (`[]`). Nonempty
sets produce attribute-specific Terraform diagnostics. Validation of unknown
values is deferred until they resolve.

```hcl
resource "heterocloud_flash_service" "website" {
  project_id = var.project_id
  name       = "website"
  image      = "nginx:stable"

  endpoint_mode = "web"
  exposure_type = "public"
  traffic_mode  = "forwarded"

  ports = [{
    name           = "http"
    protocol       = "tcp"
    container_port = 80
  }]
}
```

Web mode can also use the optional `autoscaling` object above. Existing `ip`
and `load_balancer` behavior, including TCP/UDP port support, is unchanged.

Import an existing service by service UUID:

```sh
terraform import heterocloud_flash_service.game SERVICE_UUID
```
