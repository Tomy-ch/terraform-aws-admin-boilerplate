#!/bin/sh
# Claude Code と Codex の hook から agent-hook を起動する起動部。binary は make agent-hook-build が作り、ここは置き場を
# 確かめて1度だけ起動するだけである。shell の script や shebang の無いテキストは、起動すると shell が解釈し、その終了値が
# binary の判定と区別できないので起動しない。
#
# binary が実行できる通常のファイルでないか、実行形式（ELF・Mach-O）でなければ、固定の1行を出して終わる。command-guard の
# ほかは exit 1 で、その後の終わり方は下位コマンドごとに hook の command が決める（lib/agentrules の hookCommand）。
#
# command-guard だけは止める側へ倒す。binary を起動できないときと、binary が 0（判定した）・2（deny）のほかで終わった
# ときは、exit 2 で呼び出しを止める。ただしそのときも、コマンドが build の入口（下の entries）と完全に一致すれば exit 0 で
# 通す —— 止める側へ倒れても、binary を作り直す手段だけは残すため。binary が判定できたときは、入口もその判定に従う。
# 照らすのは JSON の生の文字列で、tool_input の object の直下の "command" の値の全体が入口と一致するときだけ当たる。値の
# 中の引用符はエスケープされているので、ほかの欄や複合のコマンドへ埋め込んだ入口には当たらない。
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../../.." && pwd)
bin="${root}/tmp/bin/agent-hook"
guard=''
if [ "${1:-}" = command-guard ]; then
  guard=1
  input=$(cat)
fi
entries='make (ai-)?agent-(hook-build|rules-apply)'
# entry は、command-guard の hook の入力のコマンドが build の入口と完全に一致するかを返す。JSON の文字列の中の改行は
# エスケープされているので、生の改行は字句の間の空白であり、空白に置き換えて1行で照らす。"tool_input" と "command" の
# キーは入力にそれぞれ1つだけでなければならず（同じキーが重なると、JSON の読み手は最後の値を採るため）、"command" のキーは object の開き括弧かカンマの直後でなければならない（エスケープした引用符を
# 含む別のキーの名前の中の "command" に当たらないため）。
entry() {
  flat=$(printf '%s' "${input}" | tr '\n' ' ')
  for key in tool_input command; do
    [ "$(printf '%s\n' "${flat}" | grep -o "\"${key}\"" | wc -l | tr -d ' ')" = 1 ] || return 1
  done
  printf '%s\n' "${flat}" |
    grep -Eq "\"tool_input\"[[:space:]]*:[[:space:]]*\\{([^{}]*,)?[[:space:]]*\"command\"[[:space:]]*:[[:space:]]*\"(${entries})\""
}
fail() {
  if [ -n "${guard}" ] && entry; then exit 0; fi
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
    *) if entry; then exit 0; fi; exit 2 ;;
  esac
fi
exec "${bin}" "$@"
