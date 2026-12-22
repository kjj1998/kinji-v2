# The droplet that runs the web app (deploy/compose.yaml: web + caddy).
# DNS (Cloudflare) and the droplet's deploy/.env are managed by hand, so no secrets reach state.

# DigitalOcean rejects a key that is already registered in the account, so only the new deploy key
# is registered here; the admin key goes in through cloud-init.
resource "digitalocean_ssh_key" "deploy" {
  name       = "kinji-v2-deploy"
  public_key = var.deploy_ssh_public_key
}

resource "digitalocean_droplet" "web" {
  name     = "kinji-v2"
  region   = var.region
  size     = var.droplet_size
  image    = var.droplet_image
  ssh_keys = [digitalocean_ssh_key.deploy.fingerprint]
  backups  = false
  tags     = ["kinji-v2", "prod"]

  user_data = templatefile("${path.module}/cloud-init.yaml", {
    admin_username        = var.admin_username
    admin_ssh_public_key  = var.admin_ssh_public_key
    deploy_ssh_public_key = var.deploy_ssh_public_key
    repo_url              = var.repo_url
  })

  # cloud-init only runs on first boot, and a change to either would replace the droplet (new disk,
  # so the .env and Caddy's certificates are lost). Change keys on the droplet by hand instead.
  lifecycle {
    ignore_changes = [user_data, ssh_keys]
  }
}

# Free while assigned. Keeps the DNS record valid if the droplet is ever replaced.
resource "digitalocean_reserved_ip" "web" {
  region = var.region
}

resource "digitalocean_reserved_ip_assignment" "web" {
  ip_address = digitalocean_reserved_ip.web.ip_address
  droplet_id = digitalocean_droplet.web.id
}

resource "digitalocean_firewall" "web" {
  name        = "kinji-v2-web"
  droplet_ids = [digitalocean_droplet.web.id]

  # SSH from anywhere: GitHub-hosted runners have no fixed addresses. Keys only (cloud-init sets
  # ssh_pwauth false and disables root).
  inbound_rule {
    protocol         = "tcp"
    port_range       = "22"
    source_addresses = ["0.0.0.0/0", "::/0"]
  }

  inbound_rule {
    protocol         = "tcp"
    port_range       = "80"
    source_addresses = ["0.0.0.0/0", "::/0"]
  }

  inbound_rule {
    protocol         = "tcp"
    port_range       = "443"
    source_addresses = ["0.0.0.0/0", "::/0"]
  }

  # HTTP/3 (Caddy listens on 443/udp).
  inbound_rule {
    protocol         = "udp"
    port_range       = "443"
    source_addresses = ["0.0.0.0/0", "::/0"]
  }

  outbound_rule {
    protocol              = "tcp"
    port_range            = "53"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  outbound_rule {
    protocol              = "udp"
    port_range            = "53"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  # apt, GHCR image pulls, ACME, GitHub.
  outbound_rule {
    protocol              = "tcp"
    port_range            = "80"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  outbound_rule {
    protocol              = "tcp"
    port_range            = "443"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  # Neon Postgres. Its addresses aren't fixed, so any destination.
  outbound_rule {
    protocol              = "tcp"
    port_range            = "5432"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  # NTP, so TLS and session expiry see the right time.
  outbound_rule {
    protocol              = "udp"
    port_range            = "123"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  outbound_rule {
    protocol              = "icmp"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }
}
