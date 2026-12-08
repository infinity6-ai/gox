#!/bin/bash -e

function cmd_version() {
  go -C versionz run . version "$@" 2>/dev/null
}

function cmd_release_exists() {
  local _not=0
  local _version=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --not|-n)
        _not=1
        shift
        ;;
      *)
        _version="$1"
        shift
        ;;
    esac
  done

  if [ -z "$_version" ]; then
    _version="$(cmd_version)"
  fi
  if [ -z "$_version" ]; then
    echo "error: version could not be determined" 1>&2
    return 1
  fi

  git fetch --tags origin 2>/dev/null || git fetch --tags 2>/dev/null || true

  local _found=0
  if git rev-parse -q --verify "refs/tags/$_version" >/dev/null 2>&1 || \
     git rev-parse -q --verify "refs/tags/$_version^{commit}" >/dev/null 2>&1 || \
     git tag -l | grep -q "^$_version$" || \
     [ -n "$(git ls-remote --tags origin "refs/tags/$_version" 2>/dev/null)" ]; then
    _found=1
  fi

  if [ "$_not" -eq 1 ]; then
    if [ "$_found" -eq 1 ]; then
      echo "error: release tag already exists: $_version" 1>&2
      return 1
    else
      echo "tag $_version does not exist (OK)"
      return 0
    fi
  else
    if [ "$_found" -eq 1 ]; then
      echo "tag $_version exists"
      return 0
    else
      echo "error: release tag does not exist: $_version" 1>&2
      return 1
    fi
  fi
}

_cmd="${1?"cmd is required"}"; shift
_fn="cmd_${_cmd//-/_}"
if declare -f "$_fn" >/dev/null; then
  "$_fn" "$@"
else
  echo "error: unknown command $_cmd" 1>&2
  exit 1
fi
