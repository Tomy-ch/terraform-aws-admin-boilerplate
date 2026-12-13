variable "project" {
  description = "複製の project。`iton` に実行の識別子を続ける。複製の名前と tag `tabp:run` の値になる。"
  type        = string
  nullable    = false

  # 長さの上限を変えるときは、期待残存の宣言の project_max_length と、最も長い名前（schedule group・schedule・role の
  # `<project>-sandbox-ops-heartbeat` と policy の `<project>-sandbox-ops-chat-read`、上限64文字）を照合する。常駐の project は
  # iton で始まらない。
  validation {
    condition     = can(regex("^iton[0-9a-z]{2,12}$", var.project))
    error_message = "project は iton で始め、実行の識別子（英小文字・数字の2-12文字）を続けてください。"
  }
}

variable "permissions_boundary_arn" {
  description = "複製の role に付ける permissions boundary（検証の role の boundary）の ARN。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[A-Za-z0-9+=,.@_/-]+$", var.permissions_boundary_arn))
    error_message = "permissions_boundary_arn は customer managed policy の ARN（arn:<partition>:iam::<account>:policy/<name>）にしてください。"
  }
}
