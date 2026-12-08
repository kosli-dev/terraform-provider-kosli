terraform {
  required_providers {
    kosli = {
      source = "kosli-dev/kosli"
    }
  }
}

# A single-file policy, read from a .rego file kept next to the configuration
resource "kosli_rego_policy" "artifact_provenance" {
  identifier   = "artifact-provenance"
  name         = "Artifact provenance"
  description  = "Requires the trail to hold at least one artifact"
  input_schema = "trail"
  comment      = "Initial version"

  files = {
    "policy.rego" = file("${path.module}/policies/artifact_provenance.rego")
  }
}

# A bundle of every .rego file in a directory, keyed by its path in the bundle
resource "kosli_rego_policy" "release_checks" {
  identifier   = "release-checks"
  name         = "Release checks"
  input_schema = "trail"

  files = {
    for name in fileset("${path.module}/policies", "**/*.rego") :
    name => file("${path.module}/policies/${name}")
  }

  # How long an apply waits for Kosli to validate a new version (default 5m)
  timeouts {
    create = "10m"
    update = "10m"
  }
}

output "artifact_provenance_digest" {
  description = "Digest of the version an evaluation runs"
  value       = kosli_rego_policy.artifact_provenance.digest
}
