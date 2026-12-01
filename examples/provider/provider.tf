terraform {
  required_providers {
    brimble = {
      source  = "brimblehq/brimble"
      version = "~> 0.1"
    }
  }
}

provider "brimble" {
  api_key = var.brimble_api_key
  team_id = var.brimble_team_id
}

variable "brimble_api_key" {
  type      = string
  sensitive = true
}

variable "brimble_team_id" {
  type    = string
  default = null
}
