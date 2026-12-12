# Vault Integration Plan

This document outlines the necessary changes to integrate a dedicated Vault secrets manager (e.g., Hashicorp Vault) to handle sensitive secrets like `JWT_SECRET`, removing reliance on environment variables or hardcoded values in the configuration files.

## 1. docker-compose.yml Changes (Infrastructure)
*   **Add `vault` service**: Defines the Vault container using `hashicorp/vault:latest` on port `8200`. It requires a proper health check.
*   **Update `api` and `ai-worker`**: Services must be updated to use the `vault` service for dependency checking and must be configured to retrieve `JWT_SECRET` from the vault endpoint address (e.g., `vault:8200/v1/secret/data/.../jwt_secret`).

## 2. Makefile Changes (Build Process)
*   **Add `vault-setup` target**: This target will automate the pre-flight steps, providing clear instructions on how to initialize the Vault instance and write the first secret into the required path (`secret/data/myapp/jwt_secret`).

## 3. API Service Startup Logic (api/cmd/main.go - Conceptual)
*   The main entrypoint logic must be refactored from `os.Getenv("JWT_SECRET")` to call the Vault client SDK (e.g., `vault.Client().ReadSecret(...)`).
*   The code must handle potential Vault connection failures gracefully, falling back to a secure, audited failure state instead of using a default secret.

**Action Required:** A developer must apply these changes and create a Pull Request for review. The service-to-service communication via the `vault` service must be validated in a local environment.