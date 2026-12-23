# 語の選び方と、部分一致で照らすことは repository-wide/ADR-0210 決定2・3 が持つ。
output "cloud_words" {
  description = "project の token が部分にも含んではならない、クラウドの種類を表す語の list"
  value = tolist([
    "aws", "amazon", "gcp", "google", "azure", "microsoft", "oracle",
    "alibaba", "aliyun", "alicloud", "ibm", "tencent", "huawei",
  ])
}
