#!/usr/bin/env bash
# 从仓库根目录构建 MidCloud，不修改 VERSION 或发布产物。
set -euo pipefail

target=${1:-version}
batch=${2-1}
if (( $# > 2 )) || [[ ! $target =~ ^(version|native|docker)$ || ! $batch =~ ^[1-9][0-9]{0,8}$ ]]; then
  echo "用法: bash bin/extend-build.sh [version|native|docker] [批次正整数]" >&2
  exit 2
fi

commit=$(git rev-parse --verify HEAD)
# 按升级脚本的顺序找官方标签。只看已合入的提交，忽略本地同名标签。
tags=$(git -c versionsort.suffix=-rc. ls-remote --tags --sort=-v:refname "${UPSTREAM_REMOTE:-upstream}" 'refs/tags/v[0-9]*')
base=
while read -r oid ref; do
  [[ $ref =~ ^refs/tags/(v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?)(\^\{\})?$ ]] || continue
  if git merge-base --is-ancestor "$oid" "$commit" 2>/dev/null; then
    base=${BASH_REMATCH[1]}
    break
  fi
done <<< "$tags"
[[ -n $base ]] || { echo "缺少已合入的官方发行标签，请核对历史和 upstream 标签" >&2; exit 1; }
day=$(TZ=UTC-8 git log -1 --format=%cd --date=format-local:%Y%m%d "$commit")
sha=$(git rev-parse --short=9 "$commit")
version="$base+midcloud.$day.$batch.$sha"
echo "$version"
[[ $target != version ]] || exit 0

status=$(git status --porcelain)
[[ -z $status ]] || { echo "工作区不干净，无法标记发行版本" >&2; exit 1; }
name="midcloud-$day.$batch-$sha"
if [[ $target == docker ]]; then
  # 仅传入已提交源码和虚拟 VERSION，避免打包本地测试数据及凭据。
  git archive --format=tar --add-virtual-file="VERSION:$version" "$commit" -- . ':!VERSION' |
    docker build -t "new-api:$name" -
else
  (cd web && bun install --frozen-lockfile && VITE_REACT_APP_VERSION="$version" bun run build)
  GOOS=${GOOS:-linux} GOARCH=${GOARCH:-amd64} CGO_ENABLED=0 GOWORK=off \
    go build -trimpath -ldflags "-s -w -X github.com/QuantumNous/new-api/common.Version=$version" -o "build/new-api-$name" .
fi
