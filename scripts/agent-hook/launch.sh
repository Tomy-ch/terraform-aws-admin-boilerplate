#!/bin/sh
# Claude Code の hook から agent-hook を起動する起動部。binary は make agent-hook-build が作り、ここは置き場を
# 確かめて渡すだけである。binary が無ければ固定の1行を出して exit 1 で終わる（Claude Code は止めずに続け、
# 静的な規則だけが効く）。
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
bin="${root}/tmp/bin/agent-hook"
if [ ! -x "${bin}" ]; then
  echo 'agent-hook: binary がありません。make agent-hook-build を走らせてください' >&2
  exit 1
fi
exec "${bin}" "$@"
