#!/bin/bash -e

[ "x$I6DEV_DEBUG" != "xtrue" ] || set -x

function cmd_version() {
  go -C versionz run . version "$@"
}

function cmd_release_exists() {
  local _version="${1:-$(cmd_version)}"
  [ ! -z "$_version" ]
  echo "looking for release: $_version"
  git fetch --tags origin 2>/dev/null || git fetch --tags 2>/dev/null || true
  git rev-parse -q --verify "refs/tags/$_version" >/dev/null 2>&1 || \
    git rev-parse -q --verify "refs/tags/$_version^{commit}" >/dev/null 2>&1 || \
    git tag -l | grep -q "^$_version$" || \
    [ -n "$(git ls-remote --tags origin "refs/tags/$_version" 2>/dev/null)" ]
}

function cmd_release_not_exists() {
  if cmd_release_exists "$@"; then
    return 1
  fi
}

function cmd_release_drop() {
  local _version="${1?"version is required"}"
  if [ -z "$_version" ]; then
    echo "error: version argument is required" 1>&2
    return 1
  fi

  echo "==> Dropping release tags for version: $_version"

  local _comps=(versionz commonz godev cryptz schemaz httpz routez fsz msgz storez bqz brwjsz)
  for _k in "${_comps[@]}"; do
    git tag -d "$_k/$_version" 2>/dev/null || true
    git push --delete origin "$_k/$_version" 2>/dev/null || true
  done

  git tag -d "$_version" 2>/dev/null || true
  git push --delete origin "$_version" 2>/dev/null || true

  echo "==> Successfully dropped release tags for $_version"
}

function cmd_release_push() {
  local _version="${1:-$(cmd_version)}"
  [ ! -z "$_version" ]

  local _comps=(versionz commonz godev cryptz schemaz httpz routez fsz msgz storez bqz brwjsz)
  local _tags=()
  for _k in "${_comps[@]}"; do
    _tags+=("$_k/$_version")
  done
  _tags+=("$_version")

  echo "==> Pushing release tags for $_version to origin..."
  git push origin "${_tags[@]}"
}

function cmd_code_is_clean() {
  local _status
  _status="$(git status -s "$@")"
  if [ -n "$_status" ]; then
    echo "error: working tree is dirty:" 1>&2
    echo "$_status" 1>&2
    return 1
  fi
  echo "working tree is clean"
}

_cmd="${1?"cmd is required"}"; shift
_fn="cmd_${_cmd//-/_}"
"$_fn" "$@"
