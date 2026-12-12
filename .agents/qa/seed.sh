#!/usr/bin/env bash
# shellcheck disable=SC2046 # $(compose ...) expands to several flags on purpose
# Seed a throwaway Docker daemon with the ballast QA dataset.
# Usage: .agents/qa/seed.sh tcp://127.0.0.1:23751
# Never point it at a daemon you care about: it only adds objects, but many.
set -euo pipefail

export DOCKER_HOST=${1:?usage: seed.sh <docker host>}
unset DOCKER_CONTEXT
log_mb=${BALLAST_QA_LOG_MB:-1100} # LargeLog threshold is 1 GB
# Built images look 10 days old, so "unused images" has candidates at once.
epoch=$(($(date +%s) - 10 * 86400))
ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT

# --builder default: the CLI's current builder may be another daemon.
build() { docker buildx build --builder default --load -q --build-arg SOURCE_DATE_EPOCH=$epoch "$@" "$ctx" >/dev/null; }
compose() { echo --label com.docker.compose.project="$1" --label com.docker.compose."${3:-service}"="$2"; }
fill() { docker run --rm -v "$1":/d busybox:1.36 dd if=/dev/zero of=/d/data bs=1M count="$2" 2>/dev/null; }

docker pull -q busybox:1.36 >/dev/null
docker pull -q alpine:3.20 >/dev/null
docker tag alpine:3.20 qa/base:latest
docker tag alpine:3.20 qa/base:stable

# Five versions of one repository, sharing the busybox layer.
for v in 1 2 3 4 5; do
  printf 'FROM busybox:1.36\nRUN dd if=/dev/zero of=/payload bs=1M count=%d 2>/dev/null\n' $((v * 4)) >"$ctx/Dockerfile"
  build -t qa/shop-web:1.$v
done
# A cache mount, then a rebuild of the same tag: the first build turns dangling.
printf 'FROM alpine:3.20\nRUN --mount=type=cache,target=/cache dd if=/dev/zero of=/cache/blob bs=1M count=30 2>/dev/null\nRUN echo one >/v\n' >"$ctx/Dockerfile"
build -t qa/blog:dev
printf 'FROM alpine:3.20\nRUN --mount=type=cache,target=/cache dd if=/dev/zero of=/cache/blob bs=1M count=30 2>/dev/null\nRUN echo two >/v\n' >"$ctx/Dockerfile"
build -t qa/blog:dev

docker volume create $(compose shop db volume) shop_db >/dev/null
docker volume create $(compose shop cache volume) shop_cache >/dev/null
docker volume create $(compose shop db_old volume) shop_db_old >/dev/null
docker volume create --label ballast.protect=true backup_archive >/dev/null
fill shop_db 30
fill shop_db_old 20
fill backup_archive 10

{
  docker run -d --name shop-web-1 $(compose shop web) qa/shop-web:1.5 sleep 86400
  docker run -d --name shop-db-1 $(compose shop db) -v shop_db:/data busybox:1.36 sleep 86400
  docker run --name shop-cache-1 $(compose shop cache) -v shop_cache:/data busybox:1.36 true
  docker run -d --name blog-app-1 $(compose blog app) qa/blog:dev sleep 86400
  docker run --name blog-migrate-1 $(compose blog migrate) qa/blog:dev sh -c 'dd if=/dev/zero of=/fill bs=1M count=15 2>/dev/null'
  docker run -d --name keeper --label ballast.protect=true busybox:1.36 sleep 86400
  docker create --name never-started busybox:1.36 true
  docker run -d --name noisy-logger busybox:1.36 sh -c "head -c $((log_mb * 1000000)) /dev/zero | tr '\0' x | fold -w 8000; echo; echo seeded; sleep 86400"
} >/dev/null

# The log is written in the background: wait for its last line.
for _ in $(seq 120); do
  [ "$(docker logs --tail 1 noisy-logger 2>/dev/null)" = seeded ] && exit 0
  sleep 1
done
echo "noisy-logger did not finish its log" >&2
exit 1
