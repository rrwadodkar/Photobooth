## 🏗️ Photobooth Project Context File (Read Me for External Use)

**Last Updated:** [Current Timestamp]
**Source:** Hermes Agent Orchestration System
**Purpose:** This document captures the current architectural understanding, critical blockers, and development plan for the Photobooth system. It is intended to serve as the authoritative context for external agents (like a Telegram bot interface) resuming work.

---

### 📂 1. Project Overview
*   **Name:** Photobooth
*   **Location:** `C:\Code\Photobooth`
*   **Architecture:** Decoupled, containerized monorepo.
    *   **Backend:** Go (Handles API, Business Logic).
    *   **Client:** Separate Frontend component (SPA).
    *   **Workers:** Asynchronous processing layer (`api/nai_worker/`).
    *   **Infrastructure:** Postgres (DB), Redis (Caching), orchestrated via `docker-compose.yml`.
*   **Core Functionality:** A full-stack photo booth/memory service (details TBD, but centers around image/album management).

### ⚠️ 2. Current Development State
*   **Kanban Board:** `Photobooth`
*   **Status:** 3 High-Priority Foundational Tasks are created and assigned to the `claude-code` agent.
*   **Task Summary:**
    1.  **CI/CD Gates:** Implementing mandatory linting and unit testing (`t_e4131f85`).
    2.  **Database Migration:** Refactoring database migrations to be idempotent and version-controlled (`t_25501e9e`).
    3.  **Security:** Integrating an external secrets manager (Vault) for credentials (`t_a2084ac2`).
*   **Current Action:** **Monitoring.** We are waiting for the `claude-code` agent to start executing these foundational tasks.

### 🔬 3. Technical Audit Summary (Audit Complete)
The system is fundamentally sound but lacks key operational maturity.
*   **Key Security Risks:** Hardcoded, default secrets (e.g., JWT secret) are a critical, high-severity vulnerability.
*   **Key Architectural Flaw:** The database migration process is brittle, non-idempotent, and lacks proper tooling control.
*   **Key Technical Debt:** Lack of centralized, enforced build/test/linting gates across the entire stack.

### 🛠️ 4. Next Steps & Delegation
1.  **Focus:** The immediate, highest priority is to allow the `claude-code` agent to complete the three foundation tasks.
2.  **Execution:** I have assigned and prioritized these tasks.
3.  **Monitoring:** I will continue to monitor the `Photobooth` board for status changes.

This file captures all necessary context for resuming the work from an external source.`