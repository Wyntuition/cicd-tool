### Tickets for Requirements

Each subsection can be copied directly into a GitHub Issue. Fields included: Title, Requirement, Description, Acceptance Criteria, Definition of Done, Dependencies, Labels, Estimate.

---

### Ticket: Run a step in a pinned environment with mounts

- **Status**: In Progress (docker/podman execution implemented; shell mode pending)
- **Last Updated**: 2025-08-14
- **Requirement**: FR-001 (P0)
- **Description**: Implement `forge run step <name>` to execute `scripts/<name>.sh` inside the resolved toolchain with read-only repo mount, work/cache/artifacts mounts, and non-root UID/GID.
- **Acceptance Criteria**:
  - Running a sample step exits 0 and produces expected outputs.
  - Repo mounted read-only at `/workspace`; writable mounts at `/work`, `/cache/<name>`, `/artifacts`.
  - Non-root UID/GID mapping preserves file ownership on host.
- **Definition of Done**:
  - CLI command implemented with help and errors.
  - E2E test passes on a reference example.
- **Dependencies**: FR-002, FR-006
- **Labels**: core, cli, runtime
- **Estimate**: 5d

---

### Ticket: Produce a Step Execution Plan (SEP)

- **Status**: Done
- **Last Updated**: 2025-08-14
- **Requirement**: FR-002 (P0)
- **Description**: Generate a deterministic SEP containing command, image/dev-shell, mounts, env, network policy, and user mapping.
- **Acceptance Criteria**:
  - SEP schema validated and embedded.
  - `--explain` prints the full SEP.
- **Definition of Done**:
  - Unit tests for SEP generation from pipeline and lockfile.
- **Dependencies**: —
- **Labels**: orchestrator, planning, schema
- **Estimate**: 4d

---

### Ticket: Exact environment print for a step

- **Status**: Done
- **Last Updated**: 2025-08-14
- **Requirement**: FR-003 (P0)
- **Description**: `forge env print --for step:<name>` emits the effective env after merging sources and resolving secrets (values masked in logs; file paths shown).
- **Acceptance Criteria**:
  - Deterministic output for fixed inputs.
  - Secrets materialized to files; printed env references file paths.
- **Definition of Done**:
  - Unit tests for merge order and masking.
- **Dependencies**: —
- **Labels**: env, security, cli
- **Estimate**: 4d

---

### Ticket: Collect declared outputs as artifacts

- **Status**: Done (declared outputs collected; checksums generated)
- **Last Updated**: 2025-08-14
- **Requirement**: FR-004 (P0)
- **Description**: Collect files declared by `outputs` into `.forge/artifacts/` with checksums and metadata.
- **Acceptance Criteria**:
  - Outputs present post-run; checksums computed.
  - Idempotent collection.
- **Definition of Done**:
  - Integration test copies outputs from `scripts/build.sh` example.
- **Dependencies**: FR-001
- **Labels**: artifacts
- **Estimate**: 3d

---

### Ticket: Publish artifacts to S3/MinIO

- **Status**: Partial (aws CLI sync path implemented; native SDK pending)
- **Last Updated**: 2025-08-14
- **Requirement**: FR-005 (P1)
- **Description**: Optional publish of collected artifacts to S3/MinIO with retries and backoff.
- **Acceptance Criteria**:
  - Objects visible in bucket with metadata.
  - Retries on transient errors.
- **Definition of Done**:
  - Config documented; example upload succeeds in CI and locally.
- **Dependencies**: FR-004
- **Labels**: artifacts, s3
- **Estimate**: 3d

---

### Ticket: Cache mounts for steps

- **Status**: Done (cache mounts wired through runtime)
- **Last Updated**: 2025-08-14
- **Requirement**: FR-006 (P0)
- **Description**: Support cache declarations mounted at `/cache/<name>` with stable host paths under `.forge/cache/<name>`.
- **Acceptance Criteria**:
  - Cache persists across runs.
  - Cache key derivation includes inputs and lockfiles.
- **Definition of Done**:
  - Integration test shows `npm` cache reuse.
- **Dependencies**: FR-002
- **Labels**: cache, performance
- **Estimate**: 4d

---

### Ticket: Explain mode prints image, env, mounts, command

- **Status**: Done
- **Last Updated**: 2025-08-14
- **Requirement**: FR-007 (P1)
- **Description**: `forge run step <name> --explain` prints the SEP that would be executed (no execution).
- **Acceptance Criteria**:
  - Output includes image digest (or shell), env (masked secrets), mounts, user, network, and command.
- **Definition of Done**:
  - Unit test verifies printed fields.
- **Dependencies**: FR-002, FR-003
- **Labels**: cli, ux
- **Estimate**: 2d

---

### Ticket: Structured logs with pretty/plain modes

- **Status**: Done (zerolog; container log streaming via runtime pipes)
- **Last Updated**: 2025-08-14
- **Requirement**: FR-008 (P1)
- **Description**: Stream logs from running steps with structured fields (step id, image digest, attempt), supporting pretty and plain modes.
- **Acceptance Criteria**:
  - Toggle affects output without losing fields.
  - Logs include timing and exit status.
- **Definition of Done**:
  - Unit tests for formatting; manual check for TTY behavior.
- **Dependencies**: FR-001
- **Labels**: logging, ux
- **Estimate**: 3d

---

### Ticket: Doctor checks for local prerequisites

- **Status**: Done
- **Last Updated**: 2025-08-14
- **Requirement**: FR-009 (P1)
- **Description**: `forge doctor` verifies Docker/Podman availability, disk space, permissions, and artifact store access.
- **Acceptance Criteria**:
  - Clear actionable remediation messages.
- **Definition of Done**:
  - Unit tests for negative cases via fakes.
- **Dependencies**: —
- **Labels**: cli, dx
- **Estimate**: 2d

---

### Ticket: Record & replay failing CI runs locally

- **Status**: Not Started
- **Last Updated**: 2025-08-14
- **Requirement**: FR-010 (P2)
- **Description**: Capture env, inputs, and relevant caches from a CI run and allow local replay for a specific step.
- **Acceptance Criteria**:
  - `forge capture --from <build-id>` fetches bundle.
  - `forge run step <name> --replay <bundle>` reproduces failure deterministically.
- **Definition of Done**:
  - Integration test with a synthetic failing run.
- **Dependencies**: FR-001, FR-003, FR-004
- **Labels**: debug, ci-integration
- **Estimate**: 6d

---

### Ticket: Warm startup performance (< 2s)

- **Status**: Not Verified
- **Last Updated**: 2025-08-14
- **Requirement**: NFR-001 (P0)
- **Description**: Optimize CLI startup path, lazy-load components, parallelize non-blocking IO to ensure warm start < 2s.
- **Acceptance Criteria**:
  - Measured warm start < 2s on reference machine.
- **Definition of Done**:
  - Perf test and measurement docs.
- **Dependencies**: —
- **Labels**: performance
- **Estimate**: 2d

---

### Ticket: Deterministic toolchain from lockfile only

- **Status**: Partial (digest enforcement; lockfile not yet integrated)
- **Last Updated**: 2025-08-14
- **Requirement**: NFR-002 (P0)
- **Description**: Ensure all toolchains are resolved from `forgeflow/tools.lock.json`; optionally resolve tags to digests with `--write-lock`.
- **Acceptance Criteria**:
  - Runs fail if tools are not pinned (unless `--write-lock` specified).
- **Definition of Done**:
  - Unit tests for lock enforcement and update path.
- **Dependencies**: FR-002
- **Labels**: toolchain, reliability
- **Estimate**: 3d

---

### Ticket: Secrets via files; never logged

- **Status**: Partial (env print masks; `.forge/secrets` mounted to `/run/secrets`)
- **Last Updated**: 2025-08-14
- **Requirement**: NFR-003 (P0)
- **Description**: Secrets materialized as files under `/run/secrets/<name>` with env vars pointing to paths; logs must not contain secret values.
- **Acceptance Criteria**:
  - Static analyzer for log calls prevents printing secret values.
  - `env print` masks values.
- **Definition of Done**:
  - Unit tests verifying masking and file mounts.
- **Dependencies**: FR-003
- **Labels**: security, env
- **Estimate**: 3d

---

### Ticket: Default network none for test/lint steps

- **Status**: Done (runtime enforces network mode; default none)
- **Last Updated**: 2025-08-14
- **Requirement**: NFR-004 (P0)
- **Description**: Enforce `--network none` by default for test/lint categorized steps; allow explicit opt-in per step.
- **Acceptance Criteria**:
  - Steps without explicit network cannot reach internet.
- **Definition of Done**:
  - Integration test validates isolation.
- **Dependencies**: FR-002
- **Labels**: security, runtime
- **Estimate**: 2d

