#!/bin/bash
# Provisiona os recursos AWS locais usados por authorizer-api (idempotente).
set -euo pipefail

awslocal sns create-topic --name authorizer-api-sns-topic --query TopicArn --output text >/dev/null
echo "localstack-init: tópico SNS authorizer-api-sns-topic pronto"
