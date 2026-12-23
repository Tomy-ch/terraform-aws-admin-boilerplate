#!/bin/sh
# Claude Code の hook から agent-hook を起動する起動部。binary は make agent-hook-build が作り、ここは置き場を
# 確かめて渡すだけである。binary が実行できる通常のファイルでないか、起動できなければ、固定の1行を出して exit 1 で
# 終わる（Claude Code は止めずに続け、静的な規則だけが効く）。起動できた binary の終了値と出力はそのまま返す。
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
bin="${root}/tmp/bin/agent-hook"
if [ ! -f "${bin}" ] || [ ! -x "${bin}" ]; then
  echo 'agent-hook: binary がありません。make agent-hook-build を走らせてください' >&2
  exit 1
fi
# 引数なしの起動は stdin を読まずに使い方の誤り（1）で終わる。126 以上は起動そのものの失敗である。
rc=0
"${bin}" >/dev/null 2>&1 || rc=$?
if [ "${rc}" -ge 126 ]; then
  echo 'agent-hook: binary を起動できません。make agent-hook-build を走らせてください' >&2
  exit 1
fi
exec "${bin}" "$@"
