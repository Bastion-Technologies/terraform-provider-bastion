provider "bastion" {
  # Or set BASTION_API_KEY.
  api_key = var.bastion_api_key
}

variable "bastion_api_key" {
  type      = string
  sensitive = true
}
