#!/usr/bin/env bash
set -euo pipefail

# Common config 
REGION="ap-southeast-3"
AMI_ID="ami-034e0128913873c11"
INSTANCE_TYPE="t4g.small"
KEY_NAME="Group5-aform-riz-key"
IAM_INSTANCE_PROFILE_NAME="group5-aform-riz-ec2-role"

# Different names for the 2 instances
NAME_1="group5-aform-riz-ec2-1"
NAME_2="group5-aform-riz-ec2-2"
EIP_ALLOCATION_ID="eipalloc-013b6b1cab9b050ca"
SECURITY_GROUP_ID="sg-0a94dc88d08dc00b6"
SECURITY_GROUP_ID_2="sg-05462d496b7e22f07"
SUBNET_ID="subnet-05433f533d3ffb1d4"
SUBNET_ID_2="subnet-0bf1fc27cd9ac1780"
PRIVATE_INSTANCE_IP="172.31.151.222" 

launch_one() {
  local NAME="$1"
  local SUBNET="$2"
  local SG="$3"
  local ASSOC_PUBLIC="$4"
  local USE_IAM="$5"
  local PRIVATE_IP="$6"

  local IAM_FLAG=""
  if [ "$USE_IAM" = "true" ]; then
    IAM_FLAG="--iam-instance-profile Name=$IAM_INSTANCE_PROFILE_NAME"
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

echo "Launching instance: $NAME_1"
ID1=$(launch_one "$NAME_1" "$SUBNET_ID" "$SECURITY_GROUP_ID" "true" "true" "")

echo "Launching instance: $NAME_2"
ID2=$(launch_one "$NAME_2" "$SUBNET_ID_2" "$SECURITY_GROUP_ID_2" "false" "false" "$PRIVATE_INSTANCE_IP")

echo "Created: $ID1 ($NAME_1), $ID2 ($NAME_2)"

aws ec2 wait instance-running --region "$REGION" --instance-ids "$ID1" "$ID2"

aws ec2 associate-address \
  --region "$REGION" \
  --instance-id "$ID1" \
  --allocation-id "$EIP_ALLOCATION_ID" \
  --allow-reassociation

aws ec2 describe-instances \
  --region "$REGION" \
  --instance-ids "$ID1" "$ID2" \
  --query "Reservations[*].Instances[*].[Tags[?Key=='Name']|[0].Value,InstanceId,State.Name,PublicIpAddress]" \
  --output table
