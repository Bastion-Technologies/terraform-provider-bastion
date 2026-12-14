resource "bastion_excluded_domain" "staging" {
  domain  = "staging.example.com"
  comment = "Pre-production, not exposed to customers"
}
