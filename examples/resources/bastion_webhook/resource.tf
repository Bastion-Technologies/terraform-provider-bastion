resource "bastion_webhook" "alerts" {
  url    = "https://hooks.example.com/bastion"
  events = ["alert.created", "alert.status_changed"]
}

output "webhook_secret" {
  value     = bastion_webhook.alerts.secret
  sensitive = true
}
