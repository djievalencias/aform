#!/usr/bin/env bash
set -euo pipefail

# Common config
REGION="ap-southeast-3"
AMI_ID="ami-034e0128913873c11"
INSTANCE_TYPE="t4g.small"
KEY_NAME="Group6-aform-prod"
IAM_PUBLIC="Group6-aform-prod-public-role"
IAM_PRIVATE="Group6-aform-prod-private-role"

# Different names for the 2 instances
NAME_1="Group6-aform-prod-stateless-ec2"
NAME_2="Group6-aform-prod-stateful-ec2"
SECURITY_GROUP_ID="sg-01b5ad6dbf3bea4d4"          # Group6-aform-prod-public-sg
SECURITY_GROUP_ID_2="sg-03e5221f6929cdc3b"        # Group6-aform-prod-private-sg 
SUBNET_ID="subnet-0dabbd6389dc284ad"              # Group6-aform-prod-public-subnet  (172.31.165.0/25)
SUBNET_ID_2="subnet-0875424a7e2961624"            # Group6-aform-prod-private-subnet (172.31.165.128/25)
PRIVATE_INSTANCE_IP=""                            # leave empty — AWS assigns automatically in private subnet

launch_one() {
  local NAME="$1"
  local SUBNET="$2"
  local SG="$3"
  local ASSOC_PUBLIC="$4"
  local IAM_PROFILE="$5"
  local PRIVATE_IP="$6"

  local IAM_FLAG=""
  if [ -n "$IAM_PROFILE" ]; then
    IAM_FLAG="--iam-instance-profile Name=$IAM_PROFILE"
  fi

  local NETWORK_INTERFACE="DeviceIndex=0,SubnetId=$SUBNET,Groups=$SG,AssociatePublicIpAddress=$ASSOC_PUBLIC"
  if [ -n "$PRIVATE_IP" ]; then
    NETWORK_INTERFACE="${NETWORK_INTERFACE},PrivateIpAddress=$PRIVATE_IP"
  fi

  aws ec2 run-instances \
    --region "$REGION" \
    --image-id "$AMI_ID" \
    --instance-type "$INSTANCE_TYPE" \
    --key-name "$KEY_NAME" \
    --subnet-id "$SUBNET" \
    $IAM_FLAG \
    --count 1 \
    --network-interfaces "$NETWORK_INTERFACE" \
    --tag-specifications "ResourceType=instance,Tags=[{Key=Name,Value=$NAME},{Key=Project,Value=aform}]" \
    --query "Instances[0].InstanceId" \
    --output text
}

echo "Launching instance: $NAME_1 (public, IAM: $IAM_PUBLIC)"
ID1=$(launch_one "$NAME_1" "$SUBNET_ID" "$SECURITY_GROUP_ID" "true" "$IAM_PUBLIC" "")

echo "Launching instance: $NAME_2 (private, IAM: $IAM_PRIVATE)"
ID2=$(launch_one "$NAME_2" "$SUBNET_ID_2" "$SECURITY_GROUP_ID_2" "false" "$IAM_PRIVATE" "$PRIVATE_INSTANCE_IP")

echo "Created: $ID1 ($NAME_1), $ID2 ($NAME_2)"

aws ec2 wait instance-running --region "$REGION" --instance-ids "$ID1" "$ID2"

# EIP association skipped — attach manually after allocating one:
# aws ec2 associate-address --region "$REGION" --instance-id "$ID1" --allocation-id <eipalloc-xxx> --allow-reassociation

aws ec2 describe-instances \
  --region "$REGION" \
  --instance-ids "$ID1" "$ID2" \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId,State.Name,PublicIpAddress]" \
  --output table
