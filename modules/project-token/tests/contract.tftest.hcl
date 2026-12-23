run "cloud_words" {
  command = plan

  assert {
    condition = output.cloud_words == tolist([
      "aws", "amazon", "gcp", "google", "azure", "microsoft", "oracle",
      "alibaba", "aliyun", "alicloud", "ibm", "tencent", "huawei",
    ])
    error_message = "cloud_words が、ADR-0210 決定2 の13語と一致しません。"
  }

  assert {
    condition     = !contains(output.cloud_words, "oci")
    error_message = "cloud_words に、普通の英単語に広く現れる oci があります。"
  }

  assert {
    condition     = alltrue([for w in output.cloud_words : !strcontains("tabp", w)])
    error_message = "cloud_words のどれかが、このリポジトリの project の tabp に含まれます。"
  }
}
