#!/usr/bin/env bash
# The tree of platform-kit-org/metal that the lab runs. The lab builds the
# operator image and pk-metal from it, and applies its manifests.
#
#   metal.sh dir           print the folder of the tree; get the tree first, if it is not there
#   metal.sh ref           print the commit of the tree
#   metal.sh build <dir>   build pk-metal from the tree into <dir>
#
# metal.ref names the commit. The script clones that commit into a cache
# folder: the image tag comes from the commit, so the tree must be a clone.
#
# environment variables:
#   PK_METAL_DIR   a work tree of metal to use instead, for a change of metal
#                  that is not pushed
#   PK_METAL_REF   another commit to get (the workflows of metal set it)
set -euo pipefail

SCRIPT=${0##*/}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
REPOSITORY=https://github.com/platform-kit-org/metal

die() {
  echo "Error: $*" >&2
  exit 1
}

# Prints the commit: PK_METAL_REF, else the one in metal.ref.
ref() {
  local ref=${PK_METAL_REF:-}
  if [[ -z $ref ]]; then
    [[ -f $ROOT/metal.ref ]] || die "metal.ref is missing. It holds the commit of platform-kit-org/metal"
    ref=$(grep -v '^#' "$ROOT/metal.ref" | head -n 1 | tr -d '[:space:]')
  fi
  [[ $ref =~ ^[0-9a-f]{40}$ ]] || die "the commit of metal must be a full commit id (40 hex digits), not '$ref'"
  echo "$ref"
}

# Prints the folder of the tree. Without PK_METAL_DIR, it clones the commit
# into the cache once.
dir() {
  local ref tree tmp
  if [[ -n ${PK_METAL_DIR:-} ]]; then
    [[ -f $PK_METAL_DIR/hack/image.sh ]] \
      || die "PK_METAL_DIR=$PK_METAL_DIR is not a work tree of platform-kit-org/metal (hack/image.sh is missing)"
    (cd "$PK_METAL_DIR" && pwd)
    return
  fi
  ref=$(ref)
  tree=${XDG_CACHE_HOME:-$HOME/.cache}/platform-kit/metal-$ref
  if [[ ! -f $tree/hack/image.sh ]]; then
    command -v git >/dev/null 2>&1 || die "git is not installed. The lab clones platform-kit-org/metal with it"
    echo "  getting platform-kit-org/metal at ${ref:0:12} into $tree" >&2
    mkdir -p "$(dirname "$tree")"
    tmp=$(mktemp -d "$tree.XXXXXX")
    # One commit, without its history. GitHub gives a commit by its id.
    if ! { git -C "$tmp" init --quiet \
      && git -C "$tmp" fetch --quiet --depth 1 "$REPOSITORY" "$ref" \
      && git -C "$tmp" checkout --quiet --detach FETCH_HEAD; } >&2; then
      rm -rf "$tmp"
      die "could not get the commit $ref of $REPOSITORY. Check the network and metal.ref, or point PK_METAL_DIR at a clone of metal"
    fi
    rm -rf "$tree"
    mv "$tmp" "$tree"
  fi
  echo "$tree"
}

# Builds pk-metal into a folder. The version is the image tag, so that
# pk-metal version and the manager in the cluster can be compared.
build() {
  local out=${1:-} tree version
  [[ -n $out ]] || die "usage: $SCRIPT build <dir>"
  mkdir -p "$out"
  out=$(cd "$out" && pwd)
  tree=$(dir)
  version=$("$tree/hack/image.sh" tag)
  # go -C, not cd: the go of mise must read the mise.toml of the lab, which the
  # person trusts, and not the one of the tree.
  CGO_ENABLED=0 go -C "$tree" build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out/" ./cmd/pk-metal \
    || die "pk-metal does not build from $tree. The message above says why"
}

case "${1:-}" in
  dir) dir ;;
  ref) if [[ -n ${PK_METAL_DIR:-} ]]; then git -C "$PK_METAL_DIR" rev-parse HEAD; else ref; fi ;;
  build) build "${2:-}" ;;
  *)
    echo "usage: $SCRIPT dir | ref | build <dir>" >&2
    exit 2
    ;;
esac
