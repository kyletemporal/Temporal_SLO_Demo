# Plan-only, mocked provider: nothing here talks to Grafana.
#
# Pins the injection and tenancy controls (audit M21): the selectors that reach
# PromQL and the dashboard JSON, and the inputs the module must refuse.

mock_provider "grafana" {}

variables {
  team_name                 = "payments"
  namespace                 = "payments-prod"
  allowed_namespaces        = ["payments-prod"]
  task_queues               = ["payments.main", "refunds"]
  prometheus_datasource_uid = "prometheus"
  email_addresses           = ["oncall@example.com"]
}

run "dashboard_matcher_escapes_dot_and_survives_json" {
  command = plan

  # The rendered dashboard must parse, and the decoded PromQL must carry the
  # same regex the alerts use: a literal dot, not "any character".
  assert {
    condition     = strcontains(jsondecode(grafana_dashboard.team.config_json).panels[1].targets[0].expr, "task_queue=~\"payments\\\\.main|refunds\"")
    error_message = "dashboard task_queue matcher is not payments\\\\.main|refunds after JSON decoding"
  }
}

run "regex_task_queue_refused" {
  command = plan
  variables { task_queues = [".*"] }
  expect_failures = [var.task_queues]
}

run "quote_in_namespace_refused" {
  command = plan
  variables { namespace = "x\"} or vector(1) #" }
  expect_failures = [var.namespace]
}

run "backslash_in_team_name_refused" {
  command = plan
  variables { team_name = "pay\\ments" }
  expect_failures = [var.team_name]
}

run "other_teams_namespace_refused" {
  command = plan
  variables {
    namespace          = "orders-prod"
    allowed_namespaces = ["payments-prod"]
  }
  expect_failures = [grafana_folder.team]
}
