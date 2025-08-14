# Architecture & Design — ForgeFlow

## Objective

Guarantee script-exact local↔CI parity by making repo-versioned scripts the source of truth and using a thin, deterministic orchestrator to run them in pinned environments.

## Non‑Goals (MVP)

- Full-blown CI service replacement
- Advanced egress whitelisting beyond `--network none`
- Cloud-specific secret managers beyond first two providers

## Tech Stack Choices (Rationale)

- Language: Go
  - Single static binary, fast startup, low memory
  - Excellent cross-platform support (Linux/macOS; Windows via Docker Desktop/WSL)
  - Mature SDKs for Docker/Podman, OTEL, cloud providers
- CLI: Cobra + Viper
- Serialization: YAML (pipeline), JSON (lockfile), dotenv (`.env.local`)
- Containers: Docker Engine API and Podman Docker-compatible API (runtime-agnostic interface)
- Tracing/metrics: OpenTelemetry (OTLP exporter), Prometheus metrics endpoint (local only)
- Logging: Zerolog (structured), human-friendly pretty mode toggle
- Secrets: `.env.local`, file mounts; optional Vault, AWS Secrets Manager (gocloud.dev when feasible)
- Blob/artifacts: Local FS (MVP), S3/MinIO (aws-sdk-go-v2), GCS (phase 2)
- Config validation: JSON Schema generated from Go types, embedded in binary

## High-Level System

```mermaid
flowchart TD
  CLI[CLI (forge)] -->|commands| Orchestrator
  Orchestrator --> EnvResolver
  Orchestrator --> ToolchainResolver
  Orchestrator --> Runner
  Orchestrator --> ArtifactsCache
  Orchestrator --> LogsTracing
  Runner -->|local| OCI[OCI Runtime: Docker/Podman]
  Runner -->|remote| Agent[gRPC Agent]
```

## Core Components

1) Orchestrator (Pipeline Engine)
- Parses `forgeflow/pipeline.yml` (DAG only; no inline logic)
- Validates step contracts (inputs/outputs/tools/network)
- Produces Step Execution Plans (SEP) with image/dev-shell, mounts, env, user, network policy
- Schedules steps (topological order, parallel stages)

2) Env Resolver
- Merge order: `forgeflow/env.example` → `.env.local` → CI vars → secret providers → CLI `--env` overrides
- Materializes secrets primarily as files under `/run/secrets/<name>`
- `forge env print --for step:<name>` prints the exact env for parity

3) Toolchain Resolver
- Reads `forgeflow/tools.lock.json`
- Selects container image or generates one from `forgeflow/devshell.docker.yaml`
- Optionally resolves Nix shells or asdf toolchains (pluggable providers)

4) Runner
- Local: OCI runtime abstraction (Docker/Podman) mounts:
  - `/workspace` → repo root (read-only)
  - `/work` → `.forge/work/<step>` (rw)
  - `/cache/<cacheName>` → `.forge/cache/<cacheName>` (rw)
  - `/artifacts` → `.forge/artifacts` (rw)
- Remote: gRPC to ephemeral agents (K8s Job or VM) with same SEP

5) Artifacts & Cache Manager
- Collects declared outputs into `.forge/artifacts/`
- Cache keys derived from inputs + lockfiles
- Backends: local FS (MVP), S3/MinIO (phase 1), GCS/Azure (phase 2)

6) Logs & Tracing
- Structured logs with step id, attempt, image digest
- OTEL spans per step; local exporter or OTLP

## Package Layout (Go)

```
cmd/forge/                # Cobra CLI entry
internal/
  orchestrator/           # DAG, validation, planning, scheduling
  pipeline/               # YAML schema, loader, JSON Schema gen
  env/                    # env merge, secret providers
  toolchain/              # image/dev-shell resolution, lockfile
  runner/
    runtime/              # Docker/Podman interfaces and impls
    sep/                  # Step Execution Plan types
  artifacts/              # artifact store and cache backends
  logging/                # zerolog setup, OTEL
  config/                 # global config, paths, schema versions
  exec/                   # process utilities, TTY, signals
pkg/
  api/agent/              # gRPC agent protobufs and client
  schema/                 # embedded JSON Schemas
scripts/                  # dev tooling (not product)
```

## Key Interfaces

```go
// OCI runtime abstraction
type ContainerRuntime interface {
  Pull(ctx context.Context, imageRef string) (digest string, err error)
  Run(ctx context.Context, req RunRequest) (status int, err error)
  Logs(ctx context.Context, id string, stream io.Writer, opts LogOptions) error
}

// Secret providers
type SecretProvider interface {
  Resolve(ctx context.Context, keys []string) (map[string]SecretMaterialization, error)
}

// Artifact store
type ArtifactStore interface {
  Put(ctx context.Context, localPath, destPath string, meta map[string]string) error
  Get(ctx context.Context, srcPath, localPath string) error
  List(ctx context.Context, prefix string) ([]ArtifactInfo, error)
}

// Toolchain resolver
type ToolResolver interface {
  Resolve(ctx context.Context, step Step) (ResolvedToolchain, error)
}
```

Interfaces enable swapping implementations (Docker↔Podman, FS↔S3, Vault↔AWS SM) without changing callers.

## Data Contracts

### Pipeline (`forgeflow/pipeline.yml`)
- Versioned schema `forgeflow/schema/v1`
- Fields: `pipeline.stages[]`, `steps.<name>` with `script`, `tools`, `inputs`, `outputs`, `caches`, `network`, `publish`

### Lockfile (`forgeflow/tools.lock.json`)
- Pin exact toolchain versions and image digests
- Example shape:
```json
{
  "version": 1,
  "images": {
    "node20": "cgr.dev/chainguard/node:20@sha256:..."
  },
  "tools": {
    "node": "20.12.2",
    "pnpm": "9.1.2"
  }
}
```

### Step Execution Plan (SEP)
- Command: `scripts/<name>.sh`
- Image/dev-shell: resolved digest or shell spec
- Mounts: `/workspace`, `/work`, `/cache/<name>`, `/artifacts`
- Env: explicit list; secrets materialized to files under `/run/secrets/`
- Network: `none` (MVP) or `bridge` (full). Host allowlist is phase 2
- User: uid/gid for non-root parity

## Execution Flow

1) CLI parses command and loads pipeline
2) Orchestrator validates and builds DAG
3) For each runnable step:
   - Resolve env (including secrets)
   - Resolve toolchain (image/shell) and pull/build
   - Create SEP (mounts, user, network, command)
   - Execute via runtime; stream logs; collect status
   - On success: collect outputs to artifacts store; update caches
   - On failure: stop dependents; retain workdir for debugging

## Runtimes (Docker/Podman)

- Implement `ContainerRuntime` with Docker SDK (MVP); Podman via Docker-compatible REST socket
- Runtime selection order: `FORGE_RUNTIME` env → auto-detect sockets → Docker default
- `--network none` enforced with runtime flag
- `--user` set to host uid:gid to ensure file ownership parity

## Env & Secrets

- `.env.local` and `forgeflow/env.example` read via Viper
- Secrets providers (MVP): file-based `.forge/secrets/`, Vault, AWS SM
- Prefer mounting secrets as files; inject env vars that point to their paths

## Toolchains & Dev-Shells

- Prefer pinned images by digest in lockfile
- If only a tag is given, resolve to digest and update lockfile (opt-in `--write-lock`)
- Dev-shells:
  - Docker: build from `forgeflow/devshell.docker.yaml` → local image pinned to digest
  - Nix/asdf: implement providers returning a `RunRequest` without OCI image, executed on host (isolated work/cache dirs preserved)

## Artifacts & Caching

- Artifacts written to `.forge/artifacts/` and optionally uploaded (S3/MinIO)
- Caches mounted per declared cache; keys derived from `inputs`, `tools.lock.json`, and arbitrary `cache.key`

## Logging, Tracing, Metrics

- Zerolog with pretty/plain modes
- OTEL spans per step with attributes: image digest, cache hit/miss, attempt, duration
- Optional Prometheus metrics on `localhost:9464` during local runs

## Extensibility

- Provider interfaces for: runtime, secrets, artifacts, toolchain
- External providers can be compiled in via Go build tags or loaded via gRPC sidecars (phase 2)
- "Action packs" are plain repos supplying `scripts/` and example pipeline fragments

## Security Model

- Containers run as non-root, matching host uid/gid when possible
- Read-only mount for repo; only `/work`, `/cache`, `/artifacts` are writable
- Secrets never logged; mounted as files; env shows paths only
- Network default `none` for test/lint; opt-in for build/package

## Failure Handling

- Retries: configurable per step with exponential backoff for transient failures (network, registry)
- Timeouts: per step with cleanup hooks
- Partial re-runs: `forge run step <name> --reuse-work` reuses `.forge/work/<step>`

## Performance Targets

- CLI startup < 2s (warm)
- Image pull/build cached by digest; parallel pulls within stage
- Minimal host IO via read-only repo mount and isolated caches

## CLI Surface (MVP)

- `forge run step <name> [--explain|--shell|--local|--remote]`
- `forge run stage <name>`
- `forge run pipeline <name>`
- `forge env print --for step:<name>`
- `forge doctor`
- `forge scaffold <stack>`

## Configuration Files

- `forgeflow/pipeline.yml` — orchestration/DAG only
- `forgeflow/tools.lock.json` — toolchain pinning
- `forgeflow/env.example` — documented variables
- `forgeflow/devshell.docker.yaml` — optional dev container recipe

## Remote Agent (Phase 2)

- gRPC service that accepts SEP and executes on VM/K8s
- Agents authenticate via mTLS; fetch artifacts from same store
- Protocol identical to local runner abstraction

## Open Questions

- Egress allowlist best effort (iptables per container vs sidecar proxy)
- Windows native without WSL?
- Plugin loading: dynamic (hashi/go-plugin) vs gRPC sidecar processes

## Why Go Meets Flexibility + Ease

- Single binary distribution; simple install and upgrades
- Strong ecosystem for OCI, cloud SDKs, and instrumentation
- First-class concurrency for parallel steps and streaming logs
- Clear interfaces enable swapping providers without user-visible changes

---

This design directly implements the PRD’s script-first, hermetic, parity guarantees with pragmatic, extensible choices that work locally and in CI with the same commands.

