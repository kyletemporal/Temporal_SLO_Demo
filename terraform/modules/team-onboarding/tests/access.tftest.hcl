# Plan-only, mocked provider. Account Admin needs an explicit platform opt-in
# (audit L30): a team PR could otherwise grant it to any listed email.

mock_provider "temporalcloud" {}

variables {
  team_name          = "payments"
  regions            = ["aws-us-east-1"]
  apikey_expiry_time = "2027-01-01T00:00:00Z"
}

run "developer_allowed" {
  command = plan
  variables {
    team_members = { "dev@example.com" = { account_access = "Developer", namespace_permission = "Write" } }
  }
}

run "admin_refused_by_default" {
  command = plan
  variables {
    team_members = { "lead@example.com" = { account_access = "Admin", namespace_permission = "Admin" } }
  }
  expect_failures = [temporalcloud_user.team]
}

run "admin_allowed_with_opt_in" {
  command = plan
  variables {
    allow_admin  = true
    team_members = { "lead@example.com" = { account_access = "Admin", namespace_permission = "Admin" } }
  }
}
