data "bastion_issue_findings" "recent_core" {
  module        = "core"
  updated_since = "2026-11-01T00:00:00Z"
}

output "open_critical_findings" {
  value = [
    for f in data.bastion_issue_findings.recent_core.findings : f.id
    if f.status == "open" && f.criticality == "critical"
  ]
}
