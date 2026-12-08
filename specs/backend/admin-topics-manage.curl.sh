#!/bin/bash
# Admin: Manage Topics
# Spec: specs/backend/admin-topics-manage.yaml
# Note: run auth-login.curl.sh first to populate $COOKIE_JAR with an admin token

BASE_URL="${BASE_URL:-http://localhost:8080}"
COOKIE_JAR="${COOKIE_JAR:-/tmp/cookies.txt}"

# 200 — list every Topic, retired included
curl -sb "$COOKIE_JAR" "$BASE_URL/api/v1/admin/topics" | jq .

# 201 — create (slug derived: "security")
curl -sb "$COOKIE_JAR" -X POST "$BASE_URL/api/v1/admin/topics" \
  -H "Content-Type: application/json" -d '{"name":"Security"}' | jq .

# 400 — blank name
curl -sb "$COOKIE_JAR" -X POST "$BASE_URL/api/v1/admin/topics" \
  -H "Content-Type: application/json" -d '{"name":"  "}' | jq .

# 409 TOPIC_NAME_TAKEN — duplicate, case-insensitive
curl -sb "$COOKIE_JAR" -X POST "$BASE_URL/api/v1/admin/topics" \
  -H "Content-Type: application/json" -d '{"name":"security"}' | jq .

# 200 — rename (slug stays "security"); replace 3 with the id returned by create
curl -sb "$COOKIE_JAR" -X PATCH "$BASE_URL/api/v1/admin/topics/3" \
  -H "Content-Type: application/json" -d '{"name":"Cyber Security"}' | jq .

# 404 TOPIC_NOT_FOUND
curl -sb "$COOKIE_JAR" -X PATCH "$BASE_URL/api/v1/admin/topics/99999" \
  -H "Content-Type: application/json" -d '{"name":"Nope"}' | jq .

# 200 — retire (hidden from GET /api/v1/topics, kept on existing Events)
curl -sb "$COOKIE_JAR" -X POST "$BASE_URL/api/v1/admin/topics/3/retire" | jq .

# 409 TOPIC_ALREADY_RETIRED
curl -sb "$COOKIE_JAR" -X POST "$BASE_URL/api/v1/admin/topics/3/retire" | jq .

# 401 — anonymous
curl -s "$BASE_URL/api/v1/admin/topics" | jq .

# 403 — moderator cookie in the jar
curl -sb "$COOKIE_JAR" -X POST "$BASE_URL/api/v1/admin/topics" \
  -H "Content-Type: application/json" -d '{"name":"X"}' | jq .
