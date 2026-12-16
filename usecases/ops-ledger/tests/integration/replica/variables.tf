variable "project" {
  description = "複製の project。接頭辞 itol に実行の識別子を続ける。複製の名前と、実行の識別子の tag の値になる。"
  type        = string
  nullable    = false

  # itol + 9文字で記録の Bucket の名前（<project>-sandbox-ops-ledger-<アカウント>-ap-northeast-1-an）が63文字になる（上限は63文字）。
  # 常駐の project は itol で始まらない。
  validation {
    condition     = can(regex("^itol[0-9a-z]{2,9}$", var.project))
    error_message = "project は itol で始め、実行の識別子（英小文字・数字の2-9文字）を続けてください。"
  }
}

variable "integration_role_arn" {
  description = "検証の role（`<常駐の project>-sandbox-ci-integration`）の ARN。複製の唯一の書き手（env `sandbox` の apply）に置き、検証の中身がこの role で記録の Bucket へ書く。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/[a-z0-9]+-sandbox-ci-integration$", var.integration_role_arn))
    error_message = "integration_role_arn は path を持たない検証の role（<project>-sandbox-ci-integration）の ARN にしてください。"
  }
}
