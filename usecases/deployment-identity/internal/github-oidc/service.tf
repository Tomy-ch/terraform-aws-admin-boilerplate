# サービス基盤のリポジトリへの払い出しの読み取り（policies_service.tf）。dev・stg・prd・sandbox の plan と apply-identity の role に付ける。
resource "aws_iam_policy" "service_read" {
  count = local.service_provisioned ? 1 : 0

  name = local.service_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.service_read_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_role_policy_attachment" "service_read" {
  count = local.service_provisioned ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.service_read[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_service_read" {
  count = local.service_provisioned ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.service_read[0].arn
}
