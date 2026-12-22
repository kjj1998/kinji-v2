variable "region" {
  type        = string
  description = "DigitalOcean region."
  default     = "sgp1"
}

variable "droplet_size" {
  type        = string
  description = "Droplet size slug."
  default     = "s-1vcpu-512mb-10gb"
}

variable "droplet_image" {
  type        = string
  description = "Droplet image slug."
  default     = "ubuntu-24-04-x64"
}

variable "admin_username" {
  type        = string
  description = "The droplet's only login user; runs docker compose and is the deploy workflow's SSH_USER."
  default     = "deploy"
}

variable "admin_ssh_public_key" {
  type        = string
  description = "Your own public key (one line), for logging in by hand."
}

variable "deploy_ssh_public_key" {
  type        = string
  description = "Public half of the GitHub Actions deploy key (one line); the private half is the SSH_KEY secret."
}

variable "repo_url" {
  type        = string
  description = "Repository cloned to ~/kinji-v2 on first boot."
  default     = "https://github.com/kjj1998/kinji-v2"
}
