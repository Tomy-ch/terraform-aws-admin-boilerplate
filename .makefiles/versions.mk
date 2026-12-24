## 版のずれ検出。存在理由と検出条件は scripts/toolchain/versions/main.go の package doc
## （ADR-0501 決定19）を見よ。

.PHONY: versions-apply ## mise.toml の版を Dockerfile / go.mod の写しへ反映
.PHONY: versions-check ## 写しと mise.lock が mise.toml 通りか検証（書き換えなし・CI/hook用）
.PHONY: mise-lock ## mise.toml の版から mise.lock を書き直す（上流の API を引くので手元で走らせる。AWS CLI の署名を照らせた lock だけを置く）
.PHONY: aws-cli-signature-check ## mise.lock の AWS CLI の Linux の照合値を配布元の署名で照らす（BASE を渡すと、照合の入力が BASE と同じ変更では照らさない）
.PHONY: pin-mise-resolve ## mise.toml の min_version の mise 本体の版と配布物の sha256 を Dockerfile と setup-mise へ書く
.PHONY: pin-mise-check ## Dockerfile と setup-mise の mise 本体の版と照合値が宣言どおりか検証（書き換えなし・CI/hook用）

## ホストで起動する。写しを直す・照らす target は、その写しを入力にするイメージの build が落ちていても呼べる。
# host(toolchain/versions): toolchain-input — イメージの build の入力（写し）を直す。そのイメージを組めることを前提にしない
versions-apply:
	@$(call RUN_SCRIPT_HOST,toolchain/versions,apply)

# host(toolchain/versions): toolchain-input — イメージの build の入力（写し）と mise.lock を照らす。そのイメージを組めることを前提にしない
versions-check:
	@$(call RUN_SCRIPT_HOST,toolchain/versions,check)
	@$(call RUN_SCRIPT_HOST,toolchain/versions,lock-check)
	@$(call RUN_SCRIPT_HOST,toolchain/versions,agent-check)

# host(toolchain/versions): toolchain-input — ホストの mise で mise.lock を書き直す
mise-lock:
	@$(call RUN_SCRIPT_HOST,toolchain/versions,lock)

## BASE は ref の名前を含みうるので、make にも sh -c の本文にも展開させず、引数として渡す。make がコマンドラインの
## 値を recipe の環境へ渡すときに展開しないよう、BASE を unexport する（make 3.81 は target ごとの unexport を持たない）。
## ほかの target は BASE を recipe の字面で読み、環境からは読まない。
unexport BASE
aws-cli-signature-check: export SIGNATURE_BASE = $(call literal_value,BASE)
# host(toolchain/versions): toolchain-input — イメージの build の入力（mise.lock）の照合値を照らす
aws-cli-signature-check:
	@$(call RUN_SCRIPT_HOST_ARGS,toolchain/versions) signature-check "$$SIGNATURE_BASE"

## コンテナを経由しない。コンテナの経路は起動の前にイメージを組み直し、その mise install は Dockerfile の写しの
## mise 本体で mise.toml を読むので、min_version を上げた後は下限で落ちて、写しを直すここまで届かない。
# host(toolchain/pin-mise): github,toolchain-input — mise 本体の配布物の照合値を GitHub から引き、イメージの build の入力へ書く
pin-mise-resolve:
	@$(call RUN_SCRIPT_HOST,toolchain/pin-mise,resolve)

pin-mise-check:
	@$(call RUN_SCRIPT,toolchain/pin-mise,check)
