output "regions" {
  description = "設定を置いたリージョンの集合。usecase の Contract Test が、partition ごとの集合が届いたことを確かめるのに使う。"
  value       = toset(keys(aws_ebs_encryption_by_default.this))
}

output "default_vpc_regions" {
  description = "既定の VPC を読んだリージョンの集合。usecase の Contract Test が、集合のすべてで読むことを確かめるのに使う。"
  value       = toset(keys(data.aws_vpcs.default))
}
