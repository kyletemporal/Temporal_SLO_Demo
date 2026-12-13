# Plan-only, mocked providers: nothing here calls AWS or Temporal Cloud.
#
# Pins the confused-deputy and transport controls (audit M19, L33; SECURITY.md
# P5, P6) so they cannot quietly become optional again.

mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  # The real data source renders JSON; the mock returns a placeholder, which
  # IAM-shaped resources accept in a plan.
  mock_data "aws_iam_policy_document" {
    defaults = { json = "{\"Version\":\"2012-10-17\",\"Statement\":[]}" }
  }
}
mock_provider "temporalcloud" {}

variables {
  namespace_id                  = "orders-prod.a1b2c"
  namespace_name                = "orders-prod"
  namespace_region              = "us-east-1"
  region                        = "us-east-1"
  temporal_cloud_principal_arns = ["arn:aws:iam::111122223333:role/temporal-export-intermediary"]
  external_id                   = "from-the-cloudformation-template"
}

run "external_id_condition_and_tls_deny_are_planned" {
  command = plan

  assert {
    condition     = one(data.aws_iam_policy_document.trust.statement[0].condition).variable == "sts:ExternalId"
    error_message = "trust policy has no sts:ExternalId condition"
  }
  assert {
    condition     = one(data.aws_iam_policy_document.bucket.statement[0].condition).variable == "aws:SecureTransport"
    error_message = "bucket policy does not deny non-TLS access"
  }
  assert {
    condition     = aws_s3_bucket_lifecycle_configuration.history.rule[0].abort_incomplete_multipart_upload[0].days_after_initiation == 7
    error_message = "incomplete multipart uploads are never aborted"
  }
}

run "null_external_id_refused_without_acknowledgement" {
  command = plan
  variables { external_id = null }
  expect_failures = [aws_iam_role.export]
}

run "null_external_id_allowed_when_acknowledged" {
  command = plan
  variables {
    external_id                = null
    acknowledge_no_external_id = true
  }
  assert {
    condition     = length(data.aws_iam_policy_document.trust.statement[0].condition) == 0
    error_message = "acknowledged null external_id should emit no condition"
  }
}

run "wildcard_principal_refused" {
  command = plan
  variables { temporal_cloud_principal_arns = ["*"] }
  expect_failures = [var.temporal_cloud_principal_arns]
}

run "account_root_principal_refused" {
  command = plan
  variables { temporal_cloud_principal_arns = ["arn:aws:iam::111122223333:root"] }
  expect_failures = [var.temporal_cloud_principal_arns]
}

run "external_id_with_quote_refused" {
  command = plan
  variables { external_id = "abc\"def" }
  expect_failures = [var.external_id]
}
