#!/usr/bin/env bash
set -e

IMAGE_NAME="${1:-portops}"
DOCKER_PLATFORM="${2:-linux/amd64}"

docker build --platform "$DOCKER_PLATFORM" -f deepseek.Dockerfile -t "$IMAGE_NAME" .
