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

target "code" {
  dockerfile = "docker/runtime.Dockerfile"
  context    = "."
  tags       = ["${REGISTRY}/workspace:code-${TAG}"]
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:code-core" }
  contexts   = { "${REGISTRY}/workspace:code-core" = "target:code-core" }
  output     = PUBLISH == "true" ? [] : ["type=docker"]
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
  dockerfile = "docker/runtime.Dockerfile"
  context    = "."
  tags       = ["${REGISTRY}/workspace:platform-${TAG}"]
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:platform-core" }
  contexts   = { "${REGISTRY}/workspace:platform-core" = "target:platform-core" }
  output     = PUBLISH == "true" ? [] : ["type=docker"]
}

target "full-core" {
  dockerfile = "docker/full.Dockerfile"
  context    = "."
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:platform-core" }
  contexts   = { "${REGISTRY}/workspace:platform-core" = "target:platform-core" }
}

target "full" {
  dockerfile = "docker/runtime.Dockerfile"
  context    = "."
  tags       = ["${REGISTRY}/workspace:full-${TAG}"]
  args       = { BASE_IMAGE = "${REGISTRY}/workspace:full-core" }
  contexts   = { "${REGISTRY}/workspace:full-core" = "target:full-core" }
  output     = PUBLISH == "true" ? [] : ["type=docker"]
}
