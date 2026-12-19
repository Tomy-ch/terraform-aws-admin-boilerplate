variable "regions" {
  description = "Security Hub CSPM の標準を購読するリージョンの集合。委任管理者の指定のリージョン（modules/default-regions の used_by_partition）。"
  type        = set(string)
  nullable    = false

  validation {
    condition     = length(var.regions) > 0 && alltrue([for r in var.regions : can(regex("^[a-z]{2}(-[a-z]+)+-[0-9]+$", r))])
    error_message = "regions は、リージョンの名前を1つ以上持つ集合にしてください。"
  }
}
