#!/bin/bash -e

[ "$I6DEV_DEBUG" != "true" ] || eval "$(i6dev meta debug i6gox-build I6DEV_DEBUG)"

function cmd_comps_list() {
  # find . -maxdepth 2 -name go.mod | cut -d'/' -f2
  echo "versionz"
  echo "commonz"
  echo "cryptz"
  echo "schemaz"
  echo "httpz"
  echo "routez"
  echo "fsz" 
  echo "msgz"
  echo "storez"
  echo "bqz"
  echo "brwjsz"
  echo "execllel"
  echo "godev"
}

function cmd_comps_exec() {
  local _k=""
  cmd_comps_list | while read _k; do
    (cd "$_k" && "$@")
  done
}

function cmd_comps_run() {
  local _k=""
  cmd_comps_list | while read _k; do
    ./comp.sh "$_k" "$@"
  done
}

function cmd_work_init() {
  [ ! -f go.work.sum ] || rm go.work.sum
  [ ! -f go.work ] || rm go.work
  cmd_comps_list | xargs go work init
}

function cmd_clean() {
  cmd_comps_run clean "$@"
}

function cmd_go() {
  cmd_comps_run go "$@"
}

function cmd_uphead() {
  cmd_comps_run uphead "$@"
}

function cmd_update() {
  cmd_comps_run update "$@"
}

function cmd_codegen() {
  cmd_comps_run codegen "$@"
}

function cmd_test() {
  cmd_comps_run test "$@"
}

function cmd_test_web() {
  cmd_comps_run test_web "$@"
}

function cmd_fmt() {
  cmd_comps_run fmt "$@"
}

function cmd_force_delete_version() {
  local _version="${1?'_version'}"
  [ ! -z "$_version" ]
  cmd_comps_list | while read _k; do
    git tag -d "$_k/$_version" || true
    git push --delete origin "$_k/$_version" || true
  done
  git tag -d "$_version" || true
  git push --delete origin "$_version" || true
}

function cmd_release_exists() {
  local _version="${1:-$(./comp.sh versionz run version)}"
  [ ! -z "$_version" ]
  git fetch --tags origin 2>/dev/null || git fetch --tags 2>/dev/null || true
  git rev-parse -q --verify "refs/tags/$_version" >/dev/null 2>&1 || \
    git rev-parse -q --verify "refs/tags/$_version^{commit}" >/dev/null 2>&1 || \
    git tag -l | grep -q "$_version$" || \
    [ -n "$(git ls-remote --tags origin "refs/tags/$_version" 2>/dev/null)" ]
}

function cmd_release() {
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
  export GOPROXY=direct
  export GOPRIVATE="github.com/infinity6-ai/*"
  export GONOSUMDB="github.com/infinity6-ai/*"
  export GIT_CONFIG_COUNT=1
  export GIT_CONFIG_KEY_0="url.${_repo_dir}/.git.insteadOf"
  export GIT_CONFIG_VALUE_0="https://github.com/infinity6-ai/gox"

  GOWORK= cmd_codegen
  GOWORK=off cmd_comps_run release "$_version"
  git tag "$_version"
  git push origin "$_version"
}

function cmd_release_resume() {
  local _repo_dir="$(git rev-parse --show-toplevel)"
  export GOPROXY=direct
  export GOPRIVATE="github.com/infinity6-ai/*"
  export GONOSUMDB="github.com/infinity6-ai/*"
  export GIT_CONFIG_COUNT=1
  export GIT_CONFIG_KEY_0="url.${_repo_dir}/.git.insteadOf"
  export GIT_CONFIG_VALUE_0="https://github.com/infinity6-ai/gox"

  GOWORK= cmd_codegen
  if find . -name '*.go' | xargs grep go.code.infinity6.ai; then false gox cannot use private deps; fi
  if find . -name 'go.mod' | xargs grep go.code.infinity6.ai; then false gox cannot use private deps; fi
  [ -z "$(git status -s "$@")" ]
  if git rev-parse --verify '@{u}' >/dev/null 2>&1; then
    [ "x0" == "x$(git rev-list --count '@{u}..HEAD')" ]
  fi
  local _version="$(./comp.sh versionz run version)"
  [ ! -z "$_version" ]
  if cmd_release_exists "^$_version$" >/dev/null; then
    echo "release already exists: $_version" 1>&2
    false
  fi
  GOWORK=off cmd_comps_run release "$_version"
  git tag "$_version"
  git push origin "$_version"
}

function cmd_version-inc() {
  ./comp.sh versionz run inc
  ./comp.sh versionz run version
}

cd "$(dirname "$0")"; _cmd="${1?"cmd is required"}"; shift; "cmd_${_cmd}" "$@"

