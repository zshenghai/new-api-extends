#!/usr/bin/env bash
# Preview by default. Push one lightweight tag only after release approval.
set -euo pipefail

source_sha=${1:-}
if [[ ! $source_sha =~ ^[0-9a-f]{40}$ ]] || (( $# > 2 )) || [[ $# == 2 && ${2:-} != --push ]]; then
  echo "Usage: bash bin/extend-release-tag.sh <full SHA> [--push]" >&2
  exit 2
fi
for url in "$(git remote get-url origin)" "$(git remote get-url --push --all origin)"; do
  [[ $url =~ ^(git@github\.com:|https://github\.com/)zshenghai/new-api-extends(\.git)?$ ]] || exit 1
done
git fetch --no-tags origin refs/heads/midcloud
git merge-base --is-ancestor "$source_sha" FETCH_HEAD
test "$(git rev-parse --short=9 "$source_sha")" = "${source_sha:0:9}"
# Tag pushes run the workflows at the tagged commit, including legacy publishers.
git cat-file -e "$source_sha:bin/extend-release-tag.sh"
git diff --quiet "$source_sha" FETCH_HEAD -- .github/workflows || {
  echo "Workflow versions differ. Use workflow_dispatch on midcloud." >&2
  exit 1
}

day=$(TZ=UTC-8 git log -1 --format=%cd --date=format-local:%Y%m%d "$source_sha")
refs=$(git ls-remote --refs origin "refs/tags/midcloud-$day.*")
batch=1
while read -r _ ref; do
  if [[ $ref =~ ^refs/tags/midcloud-$day\.([1-9][0-9]{0,8})-[0-9a-f]{9}$ ]]; then
    if (( BASH_REMATCH[1] >= batch )); then batch=$((BASH_REMATCH[1]+1)); fi
  fi
done <<< "$refs"

hub=https://hub.docker.com/v2/repositories/zshworkdocker/new-api-extends
curl -fsS "$hub/" >/dev/null
while (( batch <= 999999999 )); do
  tag="midcloud-$day.$batch-${source_sha:0:9}"
  status=$(curl -sS -o /dev/null -w '%{http_code}' "$hub/tags/$tag/")
  case "$status" in
    200) ((batch+=1)); continue ;;
    404) break ;;
    *) echo "Docker Hub HTTP $status" >&2; exit 1 ;;
  esac
done
(( batch <= 999999999 )) || exit 1
echo "$tag"
if [[ ${2:-} == --push ]]; then
  result=$(git push --porcelain --no-follow-tags origin "$source_sha:refs/tags/$tag")
  [[ $result == *$'*\t'* ]] || { echo "Tag already exists; check the current run." >&2; exit 1; }
  remote=$(git ls-remote --refs origin "refs/tags/$tag")
  test "$remote" = "$source_sha"$'\t'"refs/tags/$tag"
fi
