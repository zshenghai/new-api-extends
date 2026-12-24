#!/usr/bin/env bash
# 仅准备升级。由 Codex 解决冲突、验证并按 extend-docs/extend-maintenance.md 收尾。
set -euo pipefail

upstream=${UPSTREAM_REMOTE:-upstream}
origin=${ORIGIN_REMOTE:-origin}
tag=
for arg in "$@"; do
  case "$arg" in
    --no-push) continue ;; # 兼容旧调用，准备阶段始终不推送
    v[0-9]*)
      [[ -z "$tag" ]] || { echo "只能指定一个版本" >&2; exit 2; }
      tag=$arg
      ;;
    *) echo "用法: bash bin/upgrade-upstream.sh [vX.Y.Z[-rc.N]]" >&2; exit 2 ;;
  esac
done

[[ ${TARGET_BRANCH:-midcloud} == midcloud ]] || { echo "主线仅支持 midcloud" >&2; exit 2; }
status=$(git status --porcelain)
[[ -z "$status" ]] || { echo "工作区不干净，停止升级" >&2; exit 1; }
[[ $(git branch --show-current) == midcloud ]] || { echo "请先切换到 midcloud" >&2; exit 1; }

if [[ -z "$tag" ]]; then
  # 仅从上游选版。同一版本的正式版排在 rc 之前。
  tag=$(git -c versionsort.suffix=-rc. ls-remote --refs --sort=-v:refname "$upstream" 'refs/tags/v[0-9]*' |
    awk -F/ '!found && $3 ~ /^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$/ && NF==3 { print $3; found=1 }')
fi
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] ||
  { echo "未找到有效的正式版或 rc 标签" >&2; exit 1; }
ref="refs/tags/$tag"
git fetch --no-tags "$upstream" "$ref:$ref"
commit=$(git rev-parse --verify "$ref^{commit}")
mainline="refs/remotes/$origin/midcloud"
git fetch --no-tags "$origin" "refs/heads/midcloud:$mainline"
git merge --ff-only "$mainline"
[[ $(git rev-parse HEAD) == "$(git rev-parse "$mainline")" ]] ||
  { echo "midcloud 含未推送提交，请先核对" >&2; exit 1; }

if git merge-base --is-ancestor "$commit" HEAD; then
  echo "midcloud 已包含 $tag ($commit)，无需升级"
  exit 0
fi

git switch -c "upgrade/$tag"
if ! git merge --no-edit "$ref"; then
  git diff --name-only --diff-filter=U >&2
  echo "合并失败。检查 git status，逐项处理后再验证。未推送。" >&2
  exit 1
fi
echo "已在 upgrade/$tag 合并 $commit。请按 extend-docs/extend-maintenance.md 验证并合入 midcloud。未推送。"
