#!/usr/bin/env bash
# install-tools.sh（Linux CI）：下载固定版本的 CLI 与 Mihomo release，
# 校验 SHA256，安装到全新工具目录。
# tools.lock.json 占位符 fail-closed；真实 hash 经受审 PR 落地（PRD §13.4）。
set -euo pipefail
umask 077
lock=${1:?tools.lock.json required}
out=${2:?new absolute tool dir required}
[[ "$out" == /* && ! -e "$out" ]]
mkdir -p -- "$out"
tmp=$(mktemp -d "${RUNNER_TEMP:-/tmp}/crcn-tools.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
jq -e '.schema == 1' "$lock" >/dev/null
field() { jq -er --arg k "$1" --arg f "$2" '.[$k][$f] | select(type=="string")' "$lock"; }
verify_sha() {
  local file=$1 digest=$2 actual
  [[ "$digest" =~ ^[0-9a-f]{64}$ ]] || { echo "digest format invalid" >&2; return 1; }
  actual=$(sha256sum -- "$file"); actual=${actual%% *}
  [[ "$actual" == "$digest" ]] || { echo "SHA256 mismatch" >&2; return 1; }
}
install_one() {
  local name=$1 expected_repo=$2 target=$3 repo tag asset sha binsha
  repo=$(field "$name" repo); tag=$(field "$name" tag)
  asset=$(field "$name" asset); sha=$(field "$name" sha256)
  [[ "$repo" == "$expected_repo" ]]
  [[ "$tag" =~ ^[A-Za-z0-9._-]+$ && "$tag" != -* ]]
  [[ "$asset" =~ ^[A-Za-z0-9._-]+$ && "$asset" != -* ]]
  [[ "$sha" =~ ^[0-9a-f]{64}$ ]]
  mkdir -- "$tmp/$name"
  curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
    --max-time 90 --retry 2 --max-filesize 134217728 \
    "https://github.com/$repo/releases/download/$tag/$asset" -o "$tmp/$name/download"
  verify_sha "$tmp/$name/download" "$sha"
  if [[ "$name" == mihomo ]]; then
    [[ "$asset" == *.gz ]]
    binsha=$(field "$name" binary_sha256)
    gzip -dc -- "$tmp/$name/download" > "$tmp/$name/bin"
    verify_sha "$tmp/$name/bin" "$binsha"
    install -m 0755 -- "$tmp/$name/bin" "$out/$target"
  else
    [[ "$asset" == clash-rule-cn-linux-amd64 ]]
    install -m 0755 -- "$tmp/$name/download" "$out/$target"
  fi
}
install_one cli "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY required}" clash-rule-cn
install_one mihomo MetaCubeX/mihomo mihomo
"$out/clash-rule-cn" version
"$out/mihomo" -v
