# Plan-only, mocked provider: no Temporal Cloud call. Expiries are relative to
# the clock so the test does not turn into a time bomb (audit L28).

mock_provider "temporalcloud" {}

variables {
  namespace_id  = "orders-prod.a1b2c"
  slot_a_expiry = timeadd(timestamp(), "720h")  # 30 days
  slot_b_expiry = timeadd(timestamp(), "1440h") # 60 days
}

run "valid_overlapping_slots_plan" {
  command = plan
}

run "same_expiry_refused" {
  command = plan
  variables {
    slot_a_expiry = "2099-01-01T00:00:00Z"
    slot_b_expiry = "2099-01-01T00:00:00Z"
    # Lift the lifetime cap so only the "differ" rule is under test.
    max_key_lifetime_days = 366
  }
  expect_failures = [temporalcloud_apikey.slot_a, temporalcloud_apikey.slot_b]
}

run "past_expiry_refused" {
  command = plan
  variables { slot_a_expiry = "2020-01-01T00:00:00Z" }
  expect_failures = [temporalcloud_apikey.slot_a]
}

run "far_future_expiry_refused" {
  command = plan
  variables { slot_b_expiry = timeadd(timestamp(), "8760h") } # 365 days > 90
  expect_failures = [temporalcloud_apikey.slot_b]
}

run "non_rfc3339_refused" {
  command = plan
  variables { slot_a_expiry = "next tuesday" }
  expect_failures = [var.slot_a_expiry]
}
