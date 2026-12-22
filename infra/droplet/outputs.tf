output "ip_address" {
  description = "Reserved IP: the Cloudflare A record and the SSH_HOST secret."
  value       = digitalocean_reserved_ip.web.ip_address
}
