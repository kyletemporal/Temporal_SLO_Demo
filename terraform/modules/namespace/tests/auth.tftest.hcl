# Plan-only, mocked provider (audit I8): auth-method combinations and the
# codec server's scheme are refused at plan, not discovered at apply.

mock_provider "temporalcloud" {}

variables {
  name    = "orders-prod"
  regions = ["aws-us-east-1"]
}

run "api_key_only_plans" {
  command = plan
}

run "no_auth_method_refused" {
  command = plan
  variables { api_key_auth = false }
  expect_failures = [temporalcloud_namespace.this]
}

run "dual_auth_refused_without_opt_in" {
  command = plan
  variables { accepted_client_ca = "LS0tLS1CRUdJTi0tLS0t" }
  expect_failures = [temporalcloud_namespace.this]
}

run "dual_auth_allowed_with_opt_in" {
  command = plan
  variables {
    accepted_client_ca = "LS0tLS1CRUdJTi0tLS0t"
    allow_dual_auth    = true
  }
}

run "http_codec_server_refused" {
  command = plan
  variables { codec_server = { endpoint = "http://codec.example.com" } }
  expect_failures = [var.codec_server]
}

run "https_codec_server_plans" {
  command = plan
  variables { codec_server = { endpoint = "https://codec.example.com" } }
}
