#!/usr/bin/env bash
# 仅在临时仓库中演练，不连接 GitHub。
set -euo pipefail
script="$(cd "$(dirname "$0")" && pwd)/upgrade-upstream.sh"
build="$(dirname "$script")/extend-build.sh"
tmp=$(mktemp -d)
tmp=$(cd "$tmp" && pwd)
trap 'cd / && rm -rf -- "$tmp"' EXIT
cd "$tmp"
export GIT_AUTHOR_NAME=Test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=$GIT_AUTHOR_NAME GIT_COMMITTER_EMAIL=$GIT_AUTHOR_EMAIL

git init -q -b midcloud origin
cd origin
echo base > shared
git add shared
git commit -qm base
git tag v1.0.0-rc.9
git clone -q . ../work
git clone -q . ../upstream
git commit -q --allow-empty -m fork
base=$(git rev-parse HEAD)

cd ../work
git remote add upstream ../upstream
git tag v99.0.0
[[ $(bash "$build" version 2) == v1.0.0-rc.9+midcloud.????????.2."$(git rev-parse --short=9 HEAD)" ]]
if bash "$build" version 0; then exit 1; fi
git tag v1.0.0-rc.8
git -C ../upstream commit -q --allow-empty -m moved
git -C ../upstream tag v1.0.0-rc.8
if bash "$script" v1.0.0-rc.8; then exit 1; fi
[[ $(git rev-parse v1.0.0-rc.8) == "$(git rev-parse HEAD)" ]]
bash "$script"
[[ $(git rev-parse HEAD) == "$base" && $(git branch --show-current) == midcloud ]]
if bash "$script" v99.0.0; then exit 1; fi
echo dirty > extra
if bash "$script"; then exit 1; fi
git add extra
git commit -qm local
if bash "$script"; then exit 1; fi
git switch -q -c feat/local
if bash "$script"; then exit 1; fi
git switch -q midcloud
git -C ../origin fetch -q ../work midcloud
git -C ../origin merge -q --ff-only FETCH_HEAD
base=$(git rev-parse HEAD)

cd ../upstream
git commit -q --allow-empty -m rc10
git tag v1.0.0-rc.10
git tag v2.0.0-alpha.1
cd ../work
[[ $(bash "$build") == v1.0.0-rc.9+midcloud.* ]]
bash "$script"
[[ $(git branch --show-current) == upgrade/v1.0.0-rc.10 ]]
git merge-base --is-ancestor v1.0.0-rc.10 HEAD
[[ $(bash "$build") == v1.0.0-rc.10+midcloud.* ]]
git -C ../upstream tag -a v1.0.0 -m stable
[[ $(bash "$build") == v1.0.0+midcloud.* ]]
git -C ../upstream tag -d v1.0.0
[[ $(git rev-parse midcloud) == "$base" && $(git -C ../origin rev-parse HEAD) == "$base" ]]
git switch -q midcloud

echo fork > ../origin/shared
git -C ../origin commit -qam fork
echo upstream > ../upstream/shared
git -C ../upstream commit -qam release
git -C ../upstream tag v1.0.0
if bash "$script" --no-push; then exit 1; fi
[[ $(git branch --show-current) == upgrade/v1.0.0 ]]
[[ $(git diff --name-only --diff-filter=U) == shared ]]
[[ $(git rev-parse midcloud) == "$(git -C ../origin rev-parse HEAD)" ]]
echo "升级演练通过"
