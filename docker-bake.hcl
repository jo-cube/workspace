// Build the supported workspace images with: docker buildx bake <target>

variable "REGISTRY" {
  default = "ghcr.io/jo-cube"
}

variable "TAG" {
  default = "latest"
}

variable "PUBLISH" {
  default = "false"
}

variable "WORKSPACE_IMAGE_VERSION" {
  default = "dev"
}

variable "WORKSPACE_IMAGE_REVISION" {
  default = ""
}

variable "WORKSPACE_IMAGE_CREATED" {
  default = ""
}

group "default" {
  targets = ["code"]
}

group "all" {
  targets = ["code", "platform", "full"]
}

target "base-core" {
  dockerfile = "docker/base.Dockerfile"
  context    = "."
}

target "code-core" {
  dockerfile = "docker/code.Dockerfile"
  context    = "."
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:base-core" }
  contexts   = { "${REGISTRY}/workspace:base-core" = "target:base-core" }
}

target "_runtime" {
  dockerfile = "docker/runtime.Dockerfile"
  context    = "."
  args       = { WORKSPACE_IMAGE_VERSION = WORKSPACE_IMAGE_VERSION }
  labels = {
    "org.opencontainers.image.version"  = WORKSPACE_IMAGE_VERSION != "" ? WORKSPACE_IMAGE_VERSION : "dev"
    "org.opencontainers.image.revision" = WORKSPACE_IMAGE_REVISION
    "org.opencontainers.image.created"  = WORKSPACE_IMAGE_CREATED
  }
  output = PUBLISH == "true" ? [] : ["type=docker"]
}

target "code" {
  inherits = ["_runtime"]
  tags     = ["${REGISTRY}/workspace:code-${TAG}"]
  args     = { BASE_IMAGE = "${REGISTRY}/workspace:code-core" }
  contexts = { "${REGISTRY}/workspace:code-core" = "target:code-core" }
}

target "polyglot-core" {
  dockerfile = "docker/polyglot.Dockerfile"
  context    = "."
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:code-core" }
  contexts   = { "${REGISTRY}/workspace:code-core" = "target:code-core" }
}

target "platform-core" {
  dockerfile = "docker/platform.Dockerfile"
  context    = "."
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:polyglot-core" }
  contexts   = { "${REGISTRY}/workspace:polyglot-core" = "target:polyglot-core" }
}

target "platform" {
  inherits = ["_runtime"]
  tags     = ["${REGISTRY}/workspace:platform-${TAG}"]
  args     = { BASE_IMAGE = "${REGISTRY}/workspace:platform-core" }
  contexts = { "${REGISTRY}/workspace:platform-core" = "target:platform-core" }
}

target "full-core" {
  dockerfile = "docker/full.Dockerfile"
  context    = "."
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:platform-core" }
  contexts   = { "${REGISTRY}/workspace:platform-core" = "target:platform-core" }
}

target "full" {
  inherits = ["_runtime"]
  tags     = ["${REGISTRY}/workspace:full-${TAG}"]
  args     = { BASE_IMAGE = "${REGISTRY}/workspace:full-core" }
  contexts = { "${REGISTRY}/workspace:full-core" = "target:full-core" }
}
