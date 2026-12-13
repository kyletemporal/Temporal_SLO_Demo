variable "namespace_id" {
  description = "Namespace this workload identity can write to."
  type        = string
}

variable "active_key_slot" {
  description = "Which slot Workers are currently using: a or b."
  type        = string
  default     = "a"
  validation {
    condition     = contains(["a", "b"], var.active_key_slot)
    error_message = "active_key_slot must be 'a' or 'b'."
  }
}

variable "retire_inactive_key" {
  description = <<-EOT
    Destroy the INACTIVE slot. Leave false until every Worker is confirmed to be
    using the active slot — checking deployment status, not assuming it. This is
    the step that is irreversible in the sense that matters: the old credential
    stops working immediately.
  EOT
  type        = bool
  default     = false
}

# Expiries are validated because nothing else checks them: both slots could
# share a date (so they expire together and the rotation has no overlap), a
# past date planned cleanly, and 2099 made a key that never really expires.
variable "slot_a_expiry" {
  description = "RFC3339 expiry for slot A, e.g. 2027-03-01T00:00:00Z."
  type        = string
  validation {
    condition     = can(timecmp(var.slot_a_expiry, "2000-01-01T00:00:00Z"))
    error_message = "slot_a_expiry must be an RFC3339 timestamp, e.g. 2027-03-01T00:00:00Z."
  }
}

variable "slot_b_expiry" {
  description = "RFC3339 expiry for slot B. Must differ from slot A's."
  type        = string
  validation {
    condition     = can(timecmp(var.slot_b_expiry, "2000-01-01T00:00:00Z"))
    error_message = "slot_b_expiry must be an RFC3339 timestamp, e.g. 2027-06-01T00:00:00Z."
  }
}

variable "max_key_lifetime_days" {
  description = "Longest expiry a slot may be given, counted from the plan's time."
  type        = number
  default     = 90
  validation {
    condition     = var.max_key_lifetime_days >= 1 && var.max_key_lifetime_days <= 366
    error_message = "max_key_lifetime_days must be between 1 and 366."
  }
}
