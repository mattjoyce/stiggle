#!/usr/bin/env bash
# Makes the files of a release: release/build.sh <new directory> <tag>
#
# It builds the files of the tag, and not those of the work directory. A commit
# can have more tags, and Go would then select the version. Thus it uses a copy
# that has only this tag.
#
# The programs depend only on the commit, its tag and the Go version in go.mod,
# so anybody can build them again and compare them with a release.
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:?give a directory that does not exist}
mkdir "$out"
out=$(cd "$out" && pwd)
tag=${2:?give a tag, for example v0.4.0}
source=$(mktemp -d)
trap 'rm -rf "$source"' EXIT
git init -q "$source"
git -C "$source" fetch -q --no-tags "$PWD" "refs/tags/$tag:refs/tags/$tag"
git -C "$source" checkout -q "refs/tags/$tag"
cd "$source"
export CGO_ENABLED=0 GOFLAGS=-mod=readonly
GOTOOLCHAIN=go$(awk '$1 == "go" { print $2 }' go.mod)
export GOTOOLCHAIN
targets='linux/amd64 linux/arm64 windows/amd64'

# The licences of all that is in the programs must go with them.
notices=$out/third-party-notices.txt
modules=$(for target in $targets; do
  GOOS=${target%/*} GOARCH=${target#*/} go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
done | sort -u)
{
  cat internal/page/static/third-party-notices.txt
  printf '\n\nThe program contains Go and these Go modules:\n\n'
  while read -r path version _; do echo "  $path $version"; done <<<"$modules"
  printf '\n======================================================================\nGo\n======================================================================\n\n'
  cat "$(go env GOROOT)/LICENSE"
  while read -r path version dir; do
    found=$(find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'NOTICE*' -o -iname 'COPYING*' \) ! -name 'LICENSE-LOGO' | LC_ALL=C sort)
    [ -n "$found" ] || { echo "no licence found for $path" >&2; exit 1; }
    while read -r file; do
      printf '\n======================================================================\n%s %s: %s\n======================================================================\n\n' "$path" "$version" "$(basename "$file")"
      cat "$file"
    done <<<"$found"
  done <<<"$modules"
} >"$notices"

pack() {
  local os=${1%/*} arch=${1#*/} program=stiggle
  local directory=$out/stiggle-$os-$arch
  mkdir "$directory"
  [ "$os" != windows ] || program=stiggle.exe
  GOOS=$os GOARCH=$arch go build -trimpath -ldflags='-s -w' -o "$directory/$program" .
  cp LICENSE stiggle.example.yaml "$notices" "$directory/"
  if [ "$os" = windows ]; then
    (cd "$directory" && zip -qX "$directory.zip" ./*)
  else
    tar -czf "$directory.tar.gz" -C "$directory" .
  fi
}
jobs=()
for target in $targets; do
  pack "$target" &
  jobs+=($!)
done
for job in "${jobs[@]}"; do wait "$job"; done # This stops at a build that failed.

cd "$out"
if command -v sha256sum >/dev/null; then sha256sum ./*.tar.gz ./*.zip; else shasum -a 256 ./*.tar.gz ./*.zip; fi | sed 's# \./# #' >checksums.txt
