# Atomic Monorepo Release Design

This document outlines the architecture, rationale, and exact steps to implement an **Atomic Release** workflow for the Go monorepo, replacing the current multi-push sequential process.

---

## 1. Background & Context

The repository contains multiple interconnected Go modules in topological dependency order:
```
versionz -> commonz -> execllel -> godev -> cryptz -> schemaz ->
httpz -> routez -> fsz -> msgz -> storez -> bqz -> brwjsz
```

Because downstream modules depend on the versioned module paths of upstream sibling modules (e.g., `github.com/infinity6-ai/gox/commonz v0.0.90`), each downstream `go.sum` requires the exact cryptographic tree hash (`h1:...`) of the upstream module.

To satisfy this locally without waiting for remote GitHub / Go Proxy sync, `build.sh` configures Git URL redirection:
```bash
export GOPROXY=direct
export GOPRIVATE="github.com/infinity6-ai/*"
export GONOSUMDB="github.com/infinity6-ai/*"
export GIT_CONFIG_COUNT=1
export GIT_CONFIG_KEY_0="url.${_repo_dir}/.git.insteadOf"
export GIT_CONFIG_VALUE_0="https://github.com/infinity6-ai/gox"
```
Because of this redirect, Go tools (`go mod tidy`, `go mod download`) resolve commits and tags directly from the **local `.git` folder on disk**. **Remote network access is not needed during the release loop.**

---

## 2. Problems with Current Release (`build.sh` / `comp.sh`)

Currently, `comp.sh` runs inside each component:
```bash
git add .
git commit -m "release: $_tag"
git push origin HEAD                  # Network push per component
git tag "$_tag"
git push origin "$_tag"               # Network push per component
```

This creates several issues:
1. **Partial / Broken Releases on Failure**: If component #8 encounters a problem (e.g., compile error, test regression, or network hiccup), components #1–#7 are already pushed to GitHub. The remote repo is left in an inconsistent state requiring manual tag deletion (`cmd_force_delete_version`).
2. **CI / Webhook Storms**: 13 commits and 13 tags pushed individually trigger multiple redundant CI pipeline runs and notifications on GitHub.
3. **High Latency**: 26 sequential network operations to GitHub add minutes of delay to every release.

---

## 3. The Atomic Release Solution

Because Go resolves tags from the local `.git` directory via `url.insteadOf`, all commits, module tidying, and git tagging can be performed **entirely locally**, followed by a **single atomic push** to `origin` at the very end.

```
[Start Release]
       │
       ▼
Pre-flight checks (clean git status, in sync with upstream, no private imports)
       │
       ▼
Local Topological Loop (All local operations, 0 network calls):
  For each component in order:
    1. Update go.mod dependency versions
    2. go mod tidy (resolves checksums from local .git)
    3. git commit locally ("release: <comp>/<version>")
    4. git tag locally ("<comp>/<version>")
    5. go mod download to warm local Go cache
       │
       ▼
Create root version tag locally ("<version>")
       │
       ▼
Final Push to Origin (All-or-Nothing):
  1. git push origin HEAD
  2. git push origin <tag1> <tag2> ... <tagN> <root-tag>
       │
       ▼
[Release Complete]
```

### Safety & Rollback Guarantee
If any step fails during the local loop:
* **Remote origin remains 100% untouched.**
* Local changes can be discarded cleanly with a single rollback (`git reset --hard @{u}` and deleting created local tags).

---

## 4. Implementation Details

### A. Changes to `comp.sh`

In `comp.sh`, update `cmd_release` to remove `git push origin HEAD` and `git push origin "$_tag"`. It only commits and tags locally:

```bash
function cmd_release() {
  local _version="${1?'_version'}"
  [ ! -z "$_version" ]
  [ -z "$(git status -s "$@")" ]
  if git rev-parse --verify '@{u}' >/dev/null 2>&1; then
    [ "x0" == "x$(git rev-list --count '@{u}..HEAD')" ]
  fi
  local _tag="$_comp/$_version"
  if cmd_release_exists "$_version"; then
    echo "tag already exists: $_tag" 1>&2
  else
    local _repo_dir="$(git rev-parse --show-toplevel)"
    export GOPROXY=direct
    export GOPRIVATE="github.com/infinity6-ai/*"
    export GONOSUMDB="github.com/infinity6-ai/*"
    export GIT_CONFIG_COUNT=1
    export GIT_CONFIG_KEY_0="url.${_repo_dir}/.git.insteadOf"
    export GIT_CONFIG_VALUE_0="https://github.com/infinity6-ai/gox"

    cmd_i6gox_set_version "$_version"
    [ "x$(go run . version)" == "x$_version" ]
    if [ -n "$(git status -s)" ]; then
      git add .
      git commit -m "release: $_tag"
      # REMOVED: git push origin HEAD
    fi
    git tag "$_tag"
    # REMOVED: git push origin "$_tag"

    # Cache locally for downstream components
    local _base_path="$(_go_base_path)"
    go mod download "${_base_path}/${_comp}@${_version}" || true
  fi
}
```

---

### B. Changes to `build.sh`

In `build.sh`, update `cmd_release` to:
1. Record starting commit `_start_sha` for clean rollback on error.
2. Run the loop locally with an error trap.
3. Tag the root version locally.
4. Push all commits and the specific release tags in a single push operation.

```bash
function cmd_release() {
  # 1. Pre-flight checks
  if find . -name '*.go' | xargs grep go.code.infinity6.ai; then false gox cannot use private deps; fi
  if find . -name 'go.mod' | xargs grep go.code.infinity6.ai; then false gox cannot use private deps; fi
  [ -z "$(git status -s "$@")" ]
  if git rev-parse --verify '@{u}' >/dev/null 2>&1; then
    [ "x0" == "x$(git rev-list --count '@{u}..HEAD')" ]
  fi
  local _version="$(./comp.sh versionz run version)"
  [ ! -z "$_version" ]
  if cmd_release_exists "$_version" >/dev/null; then
    echo "release already exists: $_version" 1>&2
    false
  fi

  local _repo_dir="$(git rev-parse --show-toplevel)"
  local _start_sha="$(git rev-parse HEAD)"

  # Configure local git redirection
  export GOPROXY=direct
  export GOPRIVATE="github.com/infinity6-ai/*"
  export GONOSUMDB="github.com/infinity6-ai/*"
  export GIT_CONFIG_COUNT=1
  export GIT_CONFIG_KEY_0="url.${_repo_dir}/.git.insteadOf"
  export GIT_CONFIG_VALUE_0="https://github.com/infinity6-ai/gox"

  # Error handler: if any component fails locally, rollback cleanly
  trap '
    echo "Release failed. Rolling back local changes..." >&2
    cmd_comps_list | while read _k; do
      git tag -d "$_k/$_version" 2>/dev/null || true
    done
    git tag -d "$_version" 2>/dev/null || true
    git reset --hard "$_start_sha"
  ' ERR

  GOWORK= cmd_codegen
  GOWORK=off cmd_comps_run release "$_version"
  git tag "$_version"

  # Clear error trap before push
  trap - ERR

  # 2. Push everything to origin in a single operation
  local _tags_to_push=()
  local _comp=""
  while read _comp; do
    _tags_to_push+=("$_comp/$_version")
  done < <(cmd_comps_list)
  _tags_to_push+=("$_version")

  echo "Pushing branch HEAD to origin..."
  git push origin HEAD

  echo "Pushing all ${_version} tags to origin..."
  git push origin "${_tags_to_push[@]}"
}
```

---

## 5. Summary of Benefits

| Feature | Current Implementation | Atomic Implementation |
|---|---|---|
| **Pushes to Origin** | 13–26 pushes | Exactly 2 pushes (commits + tags) |
| **Failure State** | Half-released remote repository | Zero remote pollution on failure |
| **Rollback** | Manual `cmd_force_delete_version` on GitHub | Automatic local `git reset --hard` |
| **CI Invocations** | Triggered repeatedly per component | Triggered once for the release |
| **Speed** | Slow (network-bound) | Fast (local disk execution) |
