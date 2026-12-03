# bin

## upgrade-upstream.sh

把上游发行版 tag 合并进锚点分支 `midcloud` 并推送。前置条件：工作区干净；建议在 Windows 侧 Git Bash 里执行，推送用的是 Windows 可用的 SSH key。

```bash
# 合并上游最新 v* tag 并推送
bash bin/upgrade-upstream.sh

# 指定版本 / 只本地合并不推送
bash bin/upgrade-upstream.sh v1.0.0-rc.53
bash bin/upgrade-upstream.sh v1.0.0-rc.53 --no-push
```

- 可用环境变量覆盖：`TARGET_BRANCH`（默认 `midcloud`）、`UPSTREAM_REMOTE`（默认 `upstream`）、`ORIGIN_REMOTE`（默认 `origin`）。
- 能快进就快进，分支上有本地提交时退化为普通合并；已包含目标 tag 时直接跳过。
- 合并冲突通常只在 `web/src/i18n/locales/*.json`，两边 key 取并集后执行 `cd web && bun run i18n:sync`。
- 升级开发线：`git switch <feature-branch> && git merge <tag>`，然后 `cd web && bun install && bun run build`。
