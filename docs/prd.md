Great constraint. Let’s bake **“local-first, script-exact parity”** into the PRD and the architecture so the *exact same* steps work on a laptop and inside the CI runner.

---

# PRD — “ForgeFlow” (updated for script-first, local parity)

## Goal

Guarantee that any pipeline step you run locally is *byte-for-byte* the same as what the CI runner executes—by making **scripts the source of truth**, and the pipeline just an **orchestrator** of those scripts.

## Core Principles

1. **Script-first**: All work is done by repo-versioned scripts (`scripts/`), not by YAML inlines.
2. **Hermetic by default**: Each step runs in a pinned, reproducible tool environment (container or dev-shell) defined in the repo.
3. **Single-command parity**: `forge run <target>` locally is identical to what CI does.
4. **Explicit inputs/outputs**: Every step declares env, files, network, caches, and artifacts.
5. **Debuggability**: You can drop into the exact step container/shell locally with the same env to reproduce failures.

## MVP Features (parity-oriented)

* **Repo layout convention** (enforced, but configurable):

  ```
  scripts/            # only place where "work" lives
    build.sh
    test.sh
    package.sh
    deploy.sh
  forgeflow/          # orchestration, env, and pinning
    pipeline.yml
    env.example
    devshell.(docker|nix).yaml
    tools.lock.json   # toolchain versions (node, go, terraform…)
  ```
* **Local runner CLI**: `forge run <step|stage|pipeline> [--local|--remote]`
* **Step contracts**: Each script has a light header describing:

  * required env vars, inputs, caches
  * declared tools (with versions)
  * artifacts produced
* **Environment pinning**:

  * Option A (default): **OCI dev-container** per step (Docker/Podman).
  * Option B: **Nix dev-shell** or **asdf** toolchain when containers aren’t desired.
* **CI variable mirroring**: A `forge env print` command materializes the same env var set locally that CI would inject (from `.env.local`, repo secrets, and defaults).
* **Workspace & caching**: Stable work dirs: `.forge/work/<step>` and caches at `.forge/cache/<name>`, identical pathing in local & CI.
* **Artifacts**: Declared outputs are collected to `.forge/artifacts/` and optionally pushed to S3/MinIO.
* **Live logs + TTY**: Streamed locally and in CI; toggle pretty/plain.
* **Dry run & explain mode**: Shows the exact container image, env, mounts, and command about to run.

## Phase 2

* **Record & Replay**: Capture a failing CI run’s env/files and replay locally.
* **Action packs**: Pre-vetted script packs for common stacks (Node/Go/Python/Tofu/Terraform/K8s).
* **Policy gates**: “No undeclared net” / “No unpinned tool” / “Only declared artifacts”.
* **Matrix & fan-out**: Parametrized runs using the same scripts.
* **Remote ephemeral runners**: K8s Jobs with same dev-container spec.

## Non-Functional

* Startup < 2s locally (warm container/dev-shell).
* Determinism: Toolchain resolved from repo (`tools.lock.json`) only.
* Security: Least-privileged container; secrets via mounted files, not env, when possible.

---

# Architecture (focused on parity)

## High-Level

```
CLI (forge) ──► Orchestrator (Pipeline Engine)
                  │
                  ├── Env Resolver (vars, secrets, matrix)
                  ├── Toolchain Resolver (image/dev-shell from tools.lock)
                  ├── Runner API (local container | remote agent)
                  └── Artifacts & Cache Manager
```

### Components

1. **Orchestrator**

   * Parses `forgeflow/pipeline.yml` (only orchestration/DAG).
   * Validates step contracts (inputs/outputs/tools).
   * Produces a **Step Execution Plan** (SEP) = image/dev-shell, mounts, env, command.

2. **Env Resolver**

   * Sources, in order: `forgeflow/env.example` → `.env.local` → CI provider vars → secret stores (Vault/AWS SM) → CLI overrides.
   * `forge env print --for step:test` produces the exact env.

3. **Toolchain Resolver**

   * Reads `tools.lock.json` to pick an OCI image or dev-shell.
   * Generates OCI images from `devshell.docker.yaml` if not pinned.
   * Optionally supports Nix flakes or asdf.

4. **Runner**

   * **Local**: Docker/Podman; mounts repo read-only + `.forge/work`, `.forge/cache`, `.forge/artifacts`.
   * **Remote**: gRPC to agents on VM/K8s; same SEP and images.

5. **Artifacts & Cache Manager**

   * Declared outputs are collected and checksummed.
   * Pluggable backend: local FS, S3/MinIO, GCS.
   * Cache keys derived from declared inputs + lockfiles.

6. **Logs & Tracing**

   * Structured logs (step id, attempt, image digest).
   * OTEL spans for each step; correlate CI ↔ local runs.

---

## Execution Contract (what guarantees parity)

**For each step**:

* **Command**: `scripts/<name>.sh`
* **Image/dev-shell**: Resolved from lockfile
* **Mounts**:

  * `/workspace` → repo root (read-only by default)
  * `/work` → `.forge/work/<step>`
  * `/cache/<cacheName>` → `.forge/cache/<cacheName>`
  * `/artifacts` → `.forge/artifacts`
* **Env**: Materialized by Env Resolver; secrets mounted as files at `/run/secrets/<name>` when possible
* **Network policy**: `net: none|declared-hosts` (default none for test/lint)
* **User**: non-root UID mapping for file ownership parity
* **Clock/Locale**: fixed or declared if tests depend on them

Because the **SEP** is identical, local == CI behavior.

---

# Developer Workflow

### Local

```bash
# run a single script step in its pinned environment
forge run step test

# run a stage (parallel steps permitted)
forge run stage build_and_test

# reproduce a CI failure locally with the same env and mounts
forge env print --for step test
forge run step test --explain  # show image, env, mounts, command
forge run step test --shell    # open an interactive shell in the step’s env
```

### CI

* Pipeline uses the same `forge run …` commands; runners only need Docker/Podman (or dev-shell runtime) and access to your artifact store.
* Example CI job cmd:

```bash
forge run pipeline default
```

---

# Example (concrete and minimal)

### `forgeflow/pipeline.yml`

```yaml
pipeline:
  stages:
    - name: prepare
      steps: [node_setup]
    - name: build_and_test
      parallel: true
      steps: [build, test]
    - name: package
      steps: [package]

steps:
  node_setup:
    script: scripts/node_setup.sh
    tools: { image: "cgr.dev/chainguard/node:20@sha256:…" }
    caches: [{ name: "npm", path: "/cache/npm" }]
    outputs: []

  build:
    script: scripts/build.sh
    tools: { image: "cgr.dev/chainguard/node:20@sha256:…" }
    inputs: ["package.json", "package-lock.json", "src/**"]
    caches: [{ name: "npm", path: "/cache/npm" }]
    outputs: ["dist/**"]

  test:
    script: scripts/test.sh
    tools: { image: "cgr.dev/chainguard/node:20@sha256:…" }
    inputs: ["dist/**", "src/**"]
    network: "none"
    outputs: []

  package:
    script: scripts/package.sh
    tools: { image: "ghcr.io/yourco/fpm:1.15@sha256:…" }
    inputs: ["dist/**"]
    outputs: ["artifacts/app.tar.gz"]
    publish:
      s3: { bucket: "ci-artifacts", path: "apps/${GIT_SHA}/" }
```

### `scripts/build.sh` (header = contract)

```bash
#!/usr/bin/env bash
# requires: NODE_ENV, CI (optional)
# inputs: package.json, package-lock.json, src/**
# caches: npm=/cache/npm
# outputs: dist/**
set -euo pipefail
cd /workspace
mkdir -p /cache/npm
npm ci --cache /cache/npm
npm run build
cp -r dist /artifacts/
```

*(You run this locally or in CI; the runner guarantees the same image, mounts, and env.)*

---

# Design Choices That Kill “works local, fails in CI”

* **Pin everything**: Base images w/ digests, language runtimes, CLIs (tools.lock.json).
* **No host-leaks**: Read-only repo mount; only `/work` and `/cache` are writable.
* **No hidden env**: CI provides vars via `forge env print`; locally you inherit the same through `.env.local` + secrets providers.
* **Network declared**: Tests can’t randomly reach the internet unless declared.
* **Filesystem case/locale/time**: Normalize in the container/dev-shell.
* **Same UID/GID mapping**: Avoid permission differences between laptop and runner.

---

# Nice-to-Have Enhancements (quick wins)

* **`forge doctor`**: checks Docker/Podman, disk, perms, secret backends.
* **`forge capture --from <build-id>`**: download CI run bundle (env + inputs) and replay locally.
* **`forge scaffold`**: creates `scripts/` with opinionated templates per stack.
* **Pre-commit hook**: verify every step script has a header contract and is executable.
