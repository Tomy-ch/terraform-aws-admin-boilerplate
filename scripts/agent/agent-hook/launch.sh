#!/bin/sh
# Claude Code と Codex の hook から agent-hook を起動する起動部。binary は make agent-hook-build が作り、ここは置き場を
# 確かめて1度だけ起動するだけである。binary が実行できる通常のファイルでないか、実行形式（ELF・Mach-O）でなければ、
# 固定の1行を出して exit 1 で終わる（その後の終わり方は、下位コマンドごとに hook の command が決める。lib/agentrules の
# hookCommand）。shell の script や shebang の無いテキストは、起動すると shell が解釈し、その終了値が binary の判定と
# 区別できないので起動しない。
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../../.." && pwd)
bin="${root}/tmp/bin/agent-hook"
if [ ! -f "${bin}" ] || [ ! -x "${bin}" ]; then
  echo 'agent-hook: binary がありません。make agent-hook-build を走らせてください' >&2
  exit 1
fi
magic=$(od -An -tx1 -N4 "${bin}" 2>/dev/null | tr -d ' \n') || magic=''
case "${magic}" in
  7f454c46 | cffaedfe | cefaedfe | feedfacf | feedface | cafebabe) ;;
  *)
    echo 'agent-hook: binary が実行形式ではありません。make agent-hook-build を走らせてください' >&2
    exit 1
    ;;
esac
exec "${bin}" "$@"
