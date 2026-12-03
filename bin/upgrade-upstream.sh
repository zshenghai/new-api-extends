#!/usr/bin/env bash
# 把上游发行版 tag 合并进锚点分支 midcloud 并推送。
# 用法: bin/upgrade-upstream.sh [版本tag] [--no-push]
#   bin/upgrade-upstream.sh                 # 合并上游最新 v* tag
#   bin/upgrade-upstream.sh v1.0.0-rc.53    # 指定版本
set -euo pipefail

TARGET_BRANCH=${TARGET_BRANCH:-midcloud}
UPSTREAM_REMOTE=${UPSTREAM_REMOTE:-upstream}
ORIGIN_REMOTE=${ORIGIN_REMOTE:-origin}

TAG=""
PUSH=1
for arg in "$@"; do
  case "$arg" in
    --no-push) PUSH=0 ;;
    -*) echo "未知参数: $arg" >&2; exit 2 ;;
    *) TAG=$arg ;;
  esac
done

if [ -n "$(git status --porcelain)" ]; then
  echo "工作区有未提交改动，先提交或 stash 后再升级。" >&2
  exit 1
fi

git fetch "$UPSTREAM_REMOTE" --tags --prune

if [ -z "$TAG" ]; then
  TAG=$(git tag --list 'v*' --sort=-v:refname | head -n1)
  [ -n "$TAG" ] || { echo "找不到任何 v* 版本 tag。" >&2; exit 1; }
fi
git rev-parse -q --verify "refs/tags/$TAG" >/dev/null || { echo "tag $TAG 不存在。" >&2; exit 1; }

git switch "$TARGET_BRANCH"

if git merge-base --is-ancestor "$TAG" HEAD; then
  echo "$TARGET_BRANCH 已包含 $TAG，无需合并。"
else
  # 能快进就快进，分支上有本地提交时退化为普通合并
  git merge --no-edit "$TAG" || {
    echo "" >&2
    echo "合并有冲突。项目内通常只冲突 i18n 语言包，两边 key 取并集后执行：" >&2
    echo "  cd web && bun run i18n:sync" >&2
    exit 1
  }
fi

if [ "$PUSH" = 1 ]; then
  git push "$ORIGIN_REMOTE" "$TARGET_BRANCH"
fi

echo ""
echo "完成: $TARGET_BRANCH -> $(git rev-parse --short HEAD) ($(git describe --tags --abbrev=0 2>/dev/null || echo '无 tag'))"
echo "开发线升级请逐个分支执行（预期只冲突 web/src/i18n/locales/*.json）："
echo "  git switch <feature-branch> && git merge $TAG && cd web && bun run i18n:sync && bun run build"
