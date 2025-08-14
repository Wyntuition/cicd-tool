## ForgeFlow

Script-first CI/CD orchestration with strict local↔CI parity. The exact same `scripts/` run locally and in CI inside pinned environments.

### Why

- Eliminate “works on my machine”: scripts are the source of truth; the pipeline only orchestrates.
- Deterministic, hermetic runs via pinned OCI images or dev-shells.

### Tech Stack

- Go (single static binary CLI)
- Docker/Podman for local execution
- YAML for pipeline, JSON lockfile, dotenv for env

### Repository Layout

```
scripts/                # repo-versioned work steps (you add these)
forgeflow/
  pipeline.yml          # orchestration only (DAG + step refs)
  env.example           # documented variables
  tools.lock.json       # toolchain and image digests (optional MVP)
.forge/
  work/                 # per-step working dirs (generated)
  cache/                # caches (generated)
  artifacts/            # collected outputs (generated)
  secrets/              # mount-as-files secrets (optional, local-only)
cmd/forge/              # CLI entrypoint (Go)
```

### Prerequisites

- Go 1.21+
- Docker or Podman (Docker-compatible socket)
- Optionally AWS CLI for S3 publishing

### Build

```bash
go mod tidy
go build ./...
```

The CLI binary path: `./forge` (from `cmd/forge`). You can also run `go run ./cmd/forge`.

### Quick Start

1) Author your step scripts in `scripts/` (e.g., `scripts/build.sh`).
2) Define `forgeflow/pipeline.yml` with steps referencing those scripts.
3) Optionally pin images with digests in `forgeflow/tools.lock.json`.

Run a step:

```bash
go run ./cmd/forge run step --name build --explain   # show plan
go run ./cmd/forge run step --name build             # execute in container
```

Print the effective env for a step:

```bash
go run ./cmd/forge env print --for step:build
```

Doctor checks:

```bash
go run ./cmd/forge doctor
```

Artifacts and caches:

- Outputs declared in `pipeline.yml` and anything your scripts copy to `/artifacts` appear under `.forge/artifacts/`.
- Caches are mounted at `/cache/<name>` and persist under `.forge/cache/<name>`.

Secrets:

- Place local files under `.forge/secrets/` to have them mounted at `/run/secrets/` inside the step environment. Avoid logging secret values; the CLI masks typical secret-like keys in `env print`.

### Image Pinning

- By default, images must be digest-pinned (`…@sha256:<digest>`). Override with `--allow-unpinned` while developing. Lockfile integration will be added to enforce and update digests.

### S3 Publish (Optional MVP path)

- If a step has `publish.s3` configured, and `aws` CLI is present, artifacts are uploaded via `aws s3 cp --recursive`. A native SDK path is planned.

### Roadmap Highlights

- Lockfile tooling (digest resolve and update)
- `--shell` to open the exact step environment
- Record & replay CI runs locally
- Native artifact backends (S3/GCS) and secret providers (Vault/AWS SM)

### Contributing

- Keep scripts as the source of truth for work
- Prefer explicit env and declared inputs/outputs
- Match existing formatting; avoid unrelated refactors in edits

### License

TBD

