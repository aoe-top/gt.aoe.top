#!/usr/bin/env bash
# Run from the production Compose directory: bash -s -- IMAGE@sha256:DIGEST
set -Eeuo pipefail

die() { printf 'deploy: %s\n' "$*" >&2; exit 1; }
[[ $# == 1 ]] || die 'expected exactly one immutable GHCR image reference'
image=$1
[[ $image =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._/-]*@sha256:[a-f0-9]{64}$ ]] || die 'invalid GHCR digest reference'
[[ $image != *..* && $image != *//* ]] || die 'invalid image repository'
for command in docker curl flock awk mktemp; do command -v "$command" >/dev/null || die "missing command: $command"; done
[[ -f compose.yaml && -f .env && ! -L .env ]] || die 'run in the prepared deployment directory with compose.yaml and a regular .env'
exec 9>.deploy-release.lock
flock -n 9 || die 'another deployment is running'
# Always use this exact prepared configuration; do not pick up ambient override files.
unset COMPOSE_FILE
compose() { docker compose --env-file .env -f compose.yaml "$@"; }
export SITE_IMAGE=$image
docker compose version >/dev/null
configured_images=$(compose config --images site)
grep -Fxq -- "$image" <<<"$configured_images" || die 'compose.yaml must select SITE_IMAGE for the site service'

previous_id=$(compose ps -a -q site)
previous_image=''
recovery_image=''
switched=0
env_tmp=''
if [[ -n $previous_id ]]; then
  previous_image=$(docker inspect --format '{{.Image}}' "$previous_id")
fi

ready() {
  local attempt binding host port url container actual running
  for ((attempt=0; attempt<60; attempt++)); do
    container=$(compose ps -a -q site) || container=''
    if [[ -n $container ]]; then
      actual=$(docker inspect --format '{{.Image}}' "$container") || actual=''
      running=$(docker inspect --format '{{.State.Running}}' "$container") || running=false
      binding=$(compose port site 8080 2>/dev/null) || binding=''
      binding=${binding%%$'\n'*}
      port=${binding##*:}
      host=${binding%:*}
      case "$host" in 0.0.0.0) host=127.0.0.1;; '[::]'|::) host='[::1]';; esac
      url="http://${host}:${port}/api/works"
      if [[ $running == true && $actual == "$expected_id" && $port =~ ^[0-9]+$ ]] &&
        curl --fail --silent --output /dev/null --connect-timeout 2 --max-time 5 "$url"; then
        return 0
      fi
    fi
    sleep 2
  done
  return 1
}

finish() {
  local result=$?
  trap - EXIT
  [[ -z $env_tmp ]] || rm -f "$env_tmp"
  if ((result == 0)) && [[ -n $recovery_image ]]; then
    docker image rm "$recovery_image" >/dev/null || true
  fi
  if ((result != 0 && switched)); then
    if [[ -n $recovery_image ]]; then
      printf 'deploy: restoring previous site image %s\n' "$previous_image" >&2
      export SITE_IMAGE=$recovery_image
      expected_id=$previous_image
      if compose up -d --no-build --no-deps site && ready; then
        printf 'deploy: previous site restored; deployment failed\n' >&2
      else
        printf 'deploy: ROLLBACK FAILED; retained recovery image %s for manual repair\n' "$recovery_image" >&2
      fi
    else
      printf 'deploy: first deployment failed; removing failed site container\n' >&2
      compose rm -s -f site || true
    fi
  fi
  exit "$result"
}
trap finish EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# Pull failure leaves the existing site and database untouched.
compose pull site
expected_id=$(docker image inspect --format '{{.Id}}' "$image")

# Never recreate an existing database, even if its configuration has changed.
db_id=$(compose ps -a -q db)
if [[ -z $db_id ]]; then
  compose up -d --no-build --no-deps db
else
  if [[ $(docker inspect --format '{{.State.Running}}' "$db_id") != true ]]; then
    docker start "$db_id" >/dev/null
  fi
fi
db_id=$(compose ps -a -q db)
db_healthy=false
for ((attempt=0; attempt<60; attempt++)); do
  if [[ $(docker inspect --format '{{.State.Health.Status}}' "$db_id") == healthy ]]; then
    db_healthy=true
    break
  fi
  sleep 2
done
[[ $db_healthy == true ]] || die 'database did not become healthy; site unchanged'

if [[ -n $previous_image ]]; then
  # A local build may have lost its tag. Pin the actual container image before switching.
  recovery_image="gtaoetop-release-recovery:$(date +%s)-$$"
  docker image tag "$previous_image" "$recovery_image"
fi
switched=1
compose up -d --no-build --no-deps site
ready || die 'site readiness failed'

# Persist only after verification. Copy mode/ownership before atomically replacing.
env_tmp=$(mktemp .env.deploy.XXXXXX)
cp -p .env "$env_tmp"
awk -v image="$image" '
  /^[[:space:]]*(export[[:space:]]+)?SITE_IMAGE[[:space:]]*=/ { next }
  { print }
  END { print "SITE_IMAGE=" image }
' .env > "$env_tmp"
mv -f "$env_tmp" .env
env_tmp=''
switched=0
printf 'deploy: healthy and persisted %s\n' "$image"
