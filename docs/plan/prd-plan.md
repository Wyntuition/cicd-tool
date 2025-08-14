**Feature List**

---

### MVP (Parity-Oriented)

- Script-first execution: only `scripts/` perform work; pipeline orchestrates
- Local runner CLI: `forge run <step|stage|pipeline> [--local|--remote]`
- Step contracts: headers define env, inputs, caches, outputs, tools
- Environment pinning: pinned OCI images or dev-shells from lockfile
- CI variable mirroring: `forge env print --for step:<name>`
- Workspace & caching: stable dirs `.forge/work`, `.forge/cache`, `.forge/artifacts`
- Artifacts management: collection, checksums, optional publish (FS → S3)
- Live logs + TTY: structured logs, pretty/plain toggle
- Dry run & explain: show image, env, mounts, command

### Phase 2

- Record & Replay: capture CI run bundle and replay locally
- Action packs: curated script packs (Node/Go/Python/Terraform/K8s)
- Policy gates: no undeclared net, no unpinned tools, declared artifacts only
- Matrix & fan-out: parameterized parallel runs
- Remote ephemeral runners: K8s Jobs / VMs via gRPC agents

### Non-Functional

- Startup < 2s (warm)
- Determinism from `tools.lock.json` only
- Security: least-privileged containers; secrets mounted as files

### Dependencies

- Runner depends on Toolchain Resolver and Env Resolver
- Artifacts publish depends on successful outputs and configured backend
- Policy gates depend on contract validation engine

### LOE & Timeframe (MVP)

- Core CLI + pipeline load/validate: M (2 weeks)
- Docker runtime wrapper + mounts/env: M (2 weeks)
- Env resolver + secrets (local files + 1 cloud): M (2 weeks)
- Artifacts & caches (FS + S3): M (2 weeks)
- Logs/tracing (OTEL + pretty logs): S (1 week)
- Explain/dry-run + doctor: S (1 week)
- Total MVP: ~8–10 weeks (1–2 engineers)


**Architecture Proposal**

---

- Language: Go (static binary, cross-platform, strong OCI/cloud ecosystem)
- CLI: Cobra + Viper; Logging: Zerolog; Tracing: OTEL; Metrics: Prometheus (local)
- Runtimes: Docker SDK (MVP), Podman (Docker-compatible API)
- Storage: Local FS (MVP), S3/MinIO (phase 1), GCS (phase 2)
- Secrets: `.env.local`, file mounts; Vault and AWS Secrets Manager (pluggable)

```mermaid
flowchart TD
  CLI[forge CLI] --> Orchestrator
  Orchestrator --> EnvResolver
  Orchestrator --> ToolchainResolver
  Orchestrator --> Runner
  Orchestrator --> ArtifactsCache
  Orchestrator --> LogsTracing
  Runner -->|local| Docker[Docker/Podman]
  Runner -->|remote| Agent[gRPC Agent]
```

- Security: read-only repo mount; non-root uid/gid mapping; default network none
- Performance: parallel image pulls; cache mounts; minimal startup overhead
- Scalability: remote agents; parallel stages; artifact backends


**Design Specification**

---

### CLI UX

- `forge run step <name> [--explain|--shell]`
- `forge run stage <name>`
- `forge run pipeline <name>`
- `forge env print --for step:<name>`
- `forge doctor`

Guidelines: consistent flags, human first error messages, colorized pretty logs with `--no-pretty` fallback.

### Data Models

- Pipeline (YAML): stages (ordered), steps with `script`, `tools.image|shell`, `inputs`, `outputs`, `caches`, `network`, `publish`
- Lockfile (JSON): images (digest-pinned), tool versions
- Step Execution Plan (SEP): command, image/shell, mounts, env, user, network

### APIs/Integrations

- Docker/Podman APIs for runtime
- S3-compatible APIs for artifact publish (aws-sdk-go-v2)
- Vault/AWS SM for secrets (phase 1–2)

### Flows

1) Load pipeline → validate → DAG
2) For runnable step: resolve env → resolve toolchain → create SEP → run
3) Stream logs → collect outputs → update caches → publish (optional)


**Requirements Table**

---

| ID | Type | Priority | Description | Status |
| --- | --- | --- | --- | --- |
| FR-001 | Functional | P0 | Run a step via `forge run step <name>` using pinned environment and mounts | In Progress (docker/podman exec implemented; shell pending) |
| FR-002 | Functional | P0 | Produce SEP with declared env, mounts, user, network, and command | Done |
| FR-003 | Functional | P0 | `forge env print --for step:<name>` outputs exact env materialization | Done |
| FR-004 | Functional | P0 | Collect declared outputs to `.forge/artifacts/` | Done |
| FR-005 | Functional | P1 | Publish artifacts to S3 when configured | Partial (aws CLI path; SDK pending) |
| FR-006 | Functional | P0 | Support caches mounted at `/cache/<name>` | Done |
| FR-007 | Functional | P1 | Explain mode shows image, env, mounts, command before run | Done |
| FR-008 | Functional | P1 | Pretty/plain log modes; structured logs include step id and image digest | Done |
| FR-009 | Functional | P1 | `forge doctor` validates local prerequisites | Done |
| FR-010 | Functional | P2 | Record & replay failing CI runs locally | Not Started |
| NFR-001 | Non-Functional | P0 | Startup time < 2s (warm) | Not Verified |
| NFR-002 | Non-Functional | P0 | Deterministic toolchain from `tools.lock.json` only | Partial (digest enforcement only) |
| NFR-003 | Non-Functional | P0 | Secrets mounted as files; never logged | Partial (env masking + secrets dir mount) |
| NFR-004 | Non-Functional | P0 | Default network `none` for test/lint | Done |


**Tickets**

---

1) Core: CLI skeleton with Cobra
- Description: Initialize `forge` CLI with version, `run`, `env`, `doctor` commands.
- Acceptance: Commands stubbed; help outputs; basic config path resolution.
- Labels: core, cli | Estimate: 2d

2) Pipeline loader & validator
- Description: Parse `forgeflow/pipeline.yml`, validate schema, build DAG.
- Acceptance: Invalid files rejected with clear errors; JSON Schema embedded.
- Labels: pipeline, validation | Estimate: 4d

3) Toolchain resolver + lockfile
- Description: Read `tools.lock.json`, resolve images to digests, build dev-shell image if needed.
- Acceptance: Image digest pinned; optional `--write-lock` updates lockfile.
- Labels: toolchain, containers | Estimate: 5d

4) Docker runtime implementation
- Description: Implement `ContainerRuntime` using Docker SDK, mounts, user uid/gid, network none.
- Acceptance: Step runs with expected mounts and uid; logs streamed.
- Labels: runtime, docker | Estimate: 5d

5) Env resolver & secrets (local)
- Description: Merge env sources; materialize secret files; `forge env print` output.
- Acceptance: Deterministic output; secrets masked in logs.
- Labels: env, security | Estimate: 4d

6) Artifacts & caches (FS)
- Description: Collect outputs; mount caches; compute cache keys.
- Acceptance: Outputs in `.forge/artifacts/`; cache reuse across runs.
- Labels: artifacts, cache | Estimate: 4d

7) S3 artifact publish
- Description: Optional publish to S3/MinIO.
- Acceptance: Successful upload with metadata; retries/backoff on transient errors.
- Labels: artifacts, s3 | Estimate: 3d

8) Explain & doctor
- Description: `--explain` prints SEP; `forge doctor` checks Docker, disk, perms.
- Acceptance: Human-readable explain; actionable doctor output.
- Labels: ux, cli | Estimate: 2d

9) Logging & tracing
- Description: Zerolog pretty/plain; OTEL spans per step.
- Acceptance: Spans visible in local exporter; structured logs include ids.
- Labels: observability | Estimate: 3d

10) Podman compatibility
- Description: Use Docker-compatible socket when Docker unavailable.
- Acceptance: Steps run under Podman with same mounts and network.
- Labels: runtime, podman | Estimate: 3d


**Test Cases Table**

---

| TC ID | Req ID | Type | Description | Acceptance |
| --- | --- | --- | --- | --- |
| TC-001 | FR-001 | E2E | Run `test` step from example | Exit 0; artifacts unchanged; logs streamed |
| TC-002 | FR-002 | Unit | SEP produced has correct mounts/env/user | Matches schema; values resolved |
| TC-003 | FR-003 | Unit | `env print` deterministic output | Same order and values for fixed inputs |
| TC-004 | FR-004 | Integration | Outputs collected to `.forge/artifacts/` | Files present; checksums recorded |
| TC-005 | FR-005 | Integration | Publish to S3 | Object in bucket with metadata |
| TC-006 | FR-006 | Integration | Cache directories mounted | Cache persists across runs |
| TC-007 | FR-007 | Unit | Explain mode prints SEP | Contains image, env, mounts, command |
| TC-008 | FR-008 | Unit | Pretty/plain logs toggle | Output mode respects flag |
| TC-009 | FR-009 | Unit | Doctor checks | Detects missing Docker; clear remediation |
| TC-010 | NFR-001 | Perf | Warm start latency | < 2s on reference machine |
| TC-011 | NFR-003 | Security | Secrets not logged | No secret values in logs |


**Traceability Matrix**

---

| Requirement | Features | Test Cases |
| --- | --- | --- |
| FR-001 | Local runner CLI; env pinning | TC-001 |
| FR-002 | Orchestrator; toolchain resolver | TC-002 |
| FR-003 | CI var mirroring | TC-003 |
| FR-004 | Artifacts | TC-004 |
| FR-005 | Artifacts publish | TC-005 |
| FR-006 | Workspace & caching | TC-006 |
| FR-007 | Dry run & explain | TC-007 |
| FR-008 | Live logs + TTY | TC-008 |
| FR-009 | Doctor | TC-009 |
| NFR-001 | Startup <2s | TC-010 |
| NFR-003 | Secrets as files | TC-011 |


References

- Source PRD: `docs/prd.md`
- Architecture: `docs/architecture.md`

