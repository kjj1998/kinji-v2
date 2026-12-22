terraform {
  required_version = ">= 1.17.0, < 1.18.0"
  required_providers {
    digitalocean = {
      source  = "digitalocean/digitalocean"
      version = "2.96.0"
    }
  }
  # Its own key: a shared key would make one stack plan to destroy the other's resources.
  backend "s3" {
    bucket       = "kinji-v2-tfstate-271407076537"
    key          = "droplet/terraform.tfstate"
    region       = "ap-southeast-1"
    use_lockfile = true
  }
}
