#!/bin/bash

# Import a registered account by cloud provider and account ID
terraform import kosli_cloud_capture_account.staging aws/123456789012

# An Azure subscription and a Google Cloud project
terraform import kosli_cloud_capture_account.azure azure/1b9c2f1e-52a3-4d0c-8a53-0c6f6f3a9d11
terraform import kosli_cloud_capture_account.gcp gcp/acme-prod-1
