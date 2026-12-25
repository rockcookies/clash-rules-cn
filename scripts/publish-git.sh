#!/usr/bin/env bash
# 把生成的规则快照发布到 rule 分支：首次创建 orphan 根提交，后续非 force 快进；
# 内容无变化时不产生新提交。
set -euo pipefail
snapshot=${1:?absolute snapshot directory required}
[[ "$snapshot" == /* && -d "$snapshot" ]]
gh auth setup-git
root=$(mktemp -d "${RUNNER_TEMP:-/tmp}/crcn-publish.XXXXXX")
wt="$root/worktree"
cleanup() {
  git worktree remove --force "$wt" 2>/dev/null || true
  rm -rf -- "$root"
}
trap cleanup EXIT
if git ls-remote --exit-code origin refs/heads/rule >/dev/null 2>&1; then
  git fetch --no-tags --depth=1 origin refs/heads/rule
  git worktree add --detach "$wt" FETCH_HEAD
else
  git worktree add --detach "$wt" HEAD
  git -C "$wt" checkout --orphan rule-init
fi
git -C "$wt" rm -r -f --ignore-unmatch .
cp -a -- "$snapshot/." "$wt/"
git -C "$wt" add -A
if git -C "$wt" diff --cached --quiet; then
  echo 'No changes'
  exit 0
fi
git -C "$wt" -c user.name='github-actions[bot]' \
  -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
  -c core.hooksPath=/dev/null commit -m 'chore(rules): update rule providers'
git -C "$wt" push origin HEAD:refs/heads/rule
