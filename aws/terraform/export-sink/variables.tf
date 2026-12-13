variable "namespace_id" {
  description = "Fully qualified Temporal Cloud namespace, e.g. orders-prod.a1b2c3."
  type        = string
}

variable "namespace_name" {
  description = "Short namespace name, used for bucket and role naming."
  type        = string
}

variable "namespace_region" {
  description = <<-EOT
    AWS region of the Temporal Cloud NAMESPACE, e.g. us-east-1.

    Compared against var.region by a precondition. Temporal requires the bucket
    to live in the same region as the namespace, and a mismatch produces a sink
    that provisions cleanly and silently never delivers.
  EOT
  type        = string
}

variable "region" {
  description = "AWS region for the S3 bucket. Must equal namespace_region."
  type        = string
}

variable "temporal_cloud_principal_arns" {
  description = <<-EOT
    IAM principals Temporal Cloud assumes this role from.

    NOT DEFAULTED, AND THAT IS DELIBERATE. Temporal Cloud writes using multiple
    intermediary IAM roles chosen at random — for security isolation, load
    distribution and failover — and that set is account/region specific and can
    be rotated by Temporal.

    A hardcoded guess would produce a trust policy that works right up until it
    silently does not, which is the worst possible failure for an audit trail.

    Get the real values from the CloudFormation template the Cloud UI generates:
      Namespace -> Export -> Configure -> Access method: Manual -> Template URL

    Then verify before trusting it:
      temporal cloud namespace export s3 validate \
        --namespace <ns.acct> --sink-name <name> \
        --role-arn <role-arn> --bucket-name <bucket> --region <region>
  EOT
  type        = list(string)

  validation {
    condition     = length(var.temporal_cloud_principal_arns) > 0
    error_message = "At least one Temporal Cloud principal ARN is required. Take it from the CloudFormation template in the Cloud UI — do not guess."
  }

  # A role ARN, nothing wider. "*" or an account root ("arn:aws:iam::1:root")
  # parsed and planned before, and either one trusts far more than Temporal's
  # intermediary roles.
  validation {
    condition     = alltrue([for a in var.temporal_cloud_principal_arns : can(regex("^arn:aws:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$", a))])
    error_message = "Each principal must be an IAM role ARN (arn:aws:iam::<12-digit account>:role/<name>). Wildcards and account roots are refused."
  }
}

variable "external_id" {
  description = <<-EOT
    sts:ExternalId for confused-deputy protection. REQUIRED: there is no default.

    Without it, another Temporal Cloud tenant who learns this role's ARN can
    have Temporal's shared intermediary roles assume it and write forged
    "audit" objects into the bucket.

    Use the value in the trust policy of the CloudFormation template the Cloud
    UI generates (Namespace -> Export -> Configure -> Manual). The export sink
    API itself has no external-id field (temporalcloud provider 1.7 s3 block:
    account, bucket, region, role, kms only), so this module cannot learn the
    value; a guessed one makes every AssumeRole fail and export stops.
    Confirm with `temporal cloud namespace export s3 validate` after apply.

    If that template has no ExternalId condition, set this to null AND set
    acknowledge_no_external_id = true. That is a deliberate, reviewable choice
    instead of the silent default it used to be.
  EOT
  type        = string

  validation {
    # AWS's own limits for an ExternalId: 2-1224 characters of [\w+=,.@:/-].
    # Length is checked apart from the regex: RE2 refuses repeat counts over
    # 1000, so "{2,1224}" made can() false for every value.
    condition     = var.external_id == null || (can(regex("^[A-Za-z0-9_+=,.@:/-]+$", coalesce(var.external_id, "x"))) && length(coalesce(var.external_id, "")) >= 2 && length(coalesce(var.external_id, "")) <= 1224)
    error_message = "external_id must be 2-1224 characters of letters, digits and _+=,.@:/- (AWS's ExternalId format), or null with acknowledge_no_external_id = true."
  }
}

variable "acknowledge_no_external_id" {
  description = "Set true only to run without an ExternalId condition. See external_id."
  type        = bool
  default     = false
}

variable "sink_name" {
  description = "Export sink name. Cannot be changed after creation."
  type        = string
  default     = "history-export"
}

variable "bucket_name" {
  description = "Bucket name. Defaults to temporal-history-<namespace>-<account-id>."
  type        = string
  default     = null
}

variable "abort_incomplete_multipart_days" {
  description = "Days before an unfinished multipart upload is aborted and its parts deleted."
  type        = number
  default     = 7
}

variable "kms_key_arn" {
  description = <<-EOT
    KMS key for server-side encryption. Optional.

    If you add this LATER, the IAM role must be updated too — Temporal's docs
    call this out specifically. This module handles it, but only if you re-apply;
    changing the key outside Terraform breaks export at write time.
  EOT
  type        = string
  default     = null
}

variable "enabled" {
  description = "Whether the sink is active."
  type        = bool
  default     = true
}

variable "transition_to_ia_days" {
  description = "Days before moving exported history to STANDARD_IA."
  type        = number
  default     = 90
}

variable "transition_to_glacier_days" {
  description = "Days before moving to GLACIER. Retrieval takes hours — fine for audit, not for debugging."
  type        = number
  default     = 365
}

variable "tags" {
  type    = map(string)
  default = {}
}
