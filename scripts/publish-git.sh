#!/usr/bin/env bash
# publish-git.sh（Linux CI）：把已验证的候选快照以纯快进方式提交到
# rules 分支。拒绝重写历史、force push 或过期基线（PRD §10.3, §13.5）。
set -euo pipefail
snapshot=${1:?verified absolute snapshot required}
base=${2:?baseline commit required}
mainsha=${3:?source main commit required}
app=${4:?verified CLI required}
[[ "$snapshot" == /* && -d "$snapshot" ]]
[[ "$base" =~ ^[0-9a-f]{40}$ && "$mainsha" =~ ^[0-9a-f]{40}$ ]]
"$app" verify --snapshot "$snapshot"
# Token 只授予这个受信任的发布步骤；gh 配置 Git credential helper。
gh auth setup-git
remote_sha() {
  git ls-remote --exit-code origin "refs/heads/$1" | awk 'NR==1 {print $1}'
}
[[ "$(remote_sha main)" == "$mainsha" ]] || { echo 'main moved; rerun from current main' >&2; exit 1; }
[[ "$(remote_sha rules)" == "$base" ]] || { echo 'rules moved; rerun with new baseline' >&2; exit 1; }
root=$(mktemp -d "${RUNNER_TEMP:-/tmp}/crcn-publish.XXXXXX")
wt="$root/worktree"
cleanup() { git worktree remove --force "$wt" 2>/dev/null || true; rm -rf -- "$root"; }
trap cleanup EXIT
git worktree add --detach "$wt" "$base"
# 仅限 worktree。verify 已确保快照内无 .git、隐藏文件、链接或意外路径。
git -C "$wt" rm -r --ignore-unmatch .
cp -a -- "$snapshot/." "$wt/"
git -C "$wt" add -A
if git -C "$wt" diff --cached --quiet; then
  echo 'No staged change'
  exit 0
fi
git -C "$wt" -c user.name='github-actions[bot]' \
  -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
  -c core.hooksPath=/dev/null commit -m 'chore(rules): update verified snapshot'
candidate=$(git -C "$wt" rev-parse HEAD)
# push 前短时间内复核 main；concurrency 只串行化本 workflow，
# 串行不了所有 main push。
[[ "$(remote_sha main)" == "$mainsha" ]] || { echo 'main moved before publication' >&2; exit 1; }
if ! git -C "$wt" push origin HEAD:refs/heads/rules; then
  [[ "$(remote_sha rules || true)" == "$candidate" ]] || { echo 'push failed/conflicted; rerun' >&2; exit 1; }
fi
echo "Published $candidate"
