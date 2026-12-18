variable "REGISTRY" {
  default = "registry.internal.example.com/workspace"
}

variable "TAG" {
  default = "latest"
}

// Empty means the default in the Dockerfile.
variable "BASE_IMAGE" {
  default = ""
}

variable "HTTP_PROXY" {
  default = ""
}

variable "HTTPS_PROXY" {
  default = ""
}

variable "NO_PROXY" {
  default = ""
}

group "default" {
  targets = ["enterprise"]
}

target "enterprise" {
  dockerfile = "Dockerfile"
  context    = "."
  tags       = ["${REGISTRY}:${TAG}"]
  args = {
    BASE_IMAGE      = BASE_IMAGE != "" ? BASE_IMAGE : null
    HTTP_PROXY      = HTTP_PROXY
    HTTPS_PROXY     = HTTPS_PROXY
    NO_PROXY        = NO_PROXY
    http_proxy      = HTTP_PROXY
    https_proxy     = HTTPS_PROXY
    no_proxy        = NO_PROXY
  }
  output = ["type=docker"]
}
