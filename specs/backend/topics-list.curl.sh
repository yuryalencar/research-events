#!/bin/bash
# Topics: List
# Spec: specs/backend/topics-list.yaml

BASE_URL="${BASE_URL:-http://localhost:8080}"

# 200 — all Topics ordered by name (public, no auth)
echo "==> 200 list topics"
curl -s -X GET "$BASE_URL/api/v1/topics" | jq .
