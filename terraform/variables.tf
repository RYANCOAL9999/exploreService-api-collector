variable "aws_region" {
    type    = string
    default = "your_aws_region"
}

variable "eks_cluster_name" {
    type        = string
    description = "your_eks_cluster_name"
}

variable "aws_account_id" {
    type        = string
    description = "your_aws_account_id"
}
