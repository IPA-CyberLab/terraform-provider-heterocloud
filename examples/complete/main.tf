terraform {
  required_version = ">= 1.8.0"

  required_providers {
    heterocloud = {
      source  = "ipa-cyberlab/heterocloud"
      version = "~> 0.1"
    }
  }
}

provider "heterocloud" {}

resource "heterocloud_flow_service" "conference" {
  project_id       = var.project_id
  name             = "conference"
  max_participants = 100
  max_rooms        = 1000
}

resource "heterocloud_flash_service" "game" {
  project_id            = var.project_id
  name                  = "game-server"
  image                 = "registry.heterocloud.example.com/example/game-server:latest"
  replicas              = 2
  cpu_millis            = 1000
  memory_mib            = 2048
  ephemeral_storage_gib = 10

  autoscaling = {
    min_replicas                      = 2
    max_replicas                      = 8
    target_cpu_utilization_percent    = 60
    target_memory_utilization_percent = 75
  }

  ports = [{
    name           = "game-udp"
    protocol       = "udp"
    container_port = 7777
  }]

  exposure_type        = "public"
  traffic_mode         = "forwarded"
  endpoint_mode        = "load_balancer"
  allowed_source_cidrs = []
  denied_source_cidrs  = []

  egress_mode               = "disabled"
  allow_same_organization   = false
  allowed_destination_cidrs = []
  denied_destination_cidrs  = []
  environment               = {}
  command                   = []
  arguments                 = []
}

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

resource "heterocloud_syouyu_bucket" "assets" {
  project_id    = var.project_id
  name          = "persistent-assets"
  bucket_name   = "example-persistent-assets"
  quota_bytes   = 10 * 1024 * 1024 * 1024
  quota_objects = 1000000
}
