#!/bin/sh
# Claude Code と Codex の hook から agent-hook を起動する起動部。binary は make agent-hook-build が作り、ここは置き場を
# 確かめて1度だけ起動するだけである。binary が実行できる通常のファイルでないか、実行形式（ELF・Mach-O）でなければ、
# 固定の1行を出して exit 1 で終わる（その後の終わり方は、下位コマンドごとに hook の command が決める。lib/agentrules の
# hookCommand）。shell の script や shebang の無いテキストは、起動すると shell が解釈し、その終了値が binary の判定と
# 区別できないので起動しない。
#
# command-guard だけは止める側へ倒す。binary を起動できないときと、binary が 0（判定した）・2（deny）のほかで終わった
# ときは、exit 2 で呼び出しを止める。その前に hook の入力を読み、コマンドが build の入口（下の entries）と完全に一致
# すれば、binary を起動せずに exit 0 で通す —— 止める側へ倒れても、binary を作り直す手段だけは残すため。照らすのは JSON
# の生の文字列で、"command" の値の全体が入口と一致するときだけ当たる。値の中の引用符はエスケープされているので、別の
# 欄や複合のコマンドへ埋め込んだ入口には当たらない。
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
bin="${root}/tmp/bin/agent-hook"
guard=''
if [ "${1:-}" = command-guard ]; then
  guard=1
  input=$(cat)
  entries='make (ai-)?agent-(hook-build|rules-apply)'
  if printf '%s\n' "${input}" | grep -Eq "\"command\"[[:space:]]*:[[:space:]]*\"(${entries})\""; then
    exit 0
  fi
fi
fail() {
  echo "$1" >&2
  if [ -n "${guard}" ]; then exit 2; fi
  exit 1
}
if [ ! -f "${bin}" ] || [ ! -x "${bin}" ]; then
  fail 'agent-hook: binary がありません。make agent-hook-build を走らせてください'
fi
magic=$(od -An -tx1 -N4 "${bin}" 2>/dev/null | tr -d ' \n') || magic=''
case "${magic}" in
  7f454c46 | cffaedfe | cefaedfe | feedfacf | feedface | cafebabe) ;;
  *) fail 'agent-hook: binary が実行形式ではありません。make agent-hook-build を走らせてください' ;;
esac
if [ -n "${guard}" ]; then
  status=0
  printf '%s\n' "${input}" | "${bin}" "$@" || status=$?
  case "${status}" in
    0 | 2) exit "${status}" ;;
    *) exit 2 ;;
  esac
fi
exec "${bin}" "$@"
