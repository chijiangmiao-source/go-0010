#!/usr/bin/env bash
set -euo pipefail

tmpdir=".benzhi-smoke-$$"
mkdir -p "$tmpdir"
server_pid=""
cleanup() {
  if [[ -n "${server_pid}" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid"
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$tmpdir"
}
trap cleanup EXIT

go build -o "$tmpdir/radio-review" ./cmd/server

ADDR=127.0.0.1:18080 DB_PATH="$tmpdir/review.db" "$tmpdir/radio-review" >"$tmpdir/server.log" 2>&1 &
server_pid="$!"

for _ in $(seq 1 50); do
  if curl -fsS "http://127.0.0.1:18080/" >"$tmpdir/index.html"; then
    break
  fi
  sleep 0.1
done

index="$(cat "$tmpdir/index.html")"
[[ "$index" == *"射电瞬态候选复核"* ]]

payload="$tmpdir/observation.json"
{
  printf '{"observed_at":"2026-08-26T00:00:00Z","sample_interval_us":1000,'
  printf '"frequencies_mhz":['
  for c in $(seq 0 15); do
    [[ "$c" -gt 0 ]] && printf ','
    printf '%s' "$((400 + c))"
  done
  printf '],"beams":[{"id":"beam-a","power_matrix":['
  for c in $(seq 0 15); do
    [[ "$c" -gt 0 ]] && printf ','
    printf '['
    for s in $(seq 0 127); do
      [[ "$s" -gt 0 ]] && printf ','
      value=$(( (s + c) % 5 - 2 ))
      if [[ "$s" -eq 40 ]]; then
        value=$((value + 80))
      fi
      printf '%s' "$value"
    done
    printf ']'
  done
  printf ']}],"search_parameters":{"dm_min":0,"dm_max":0,"dm_step":1,'
  printf '"snr_threshold":10,"widths":[1],"max_bad_channel_ratio":0.5,'
  printf '"coincidence_beam_threshold":2}}'
} >"$payload"

import_response="$(curl -fsS -H 'Content-Type: application/json' --data-binary "@$payload" "http://127.0.0.1:18080/api/v1/observations")"
[[ "$import_response" == *"version_id"* ]]
version_id="$(sed -n 's/.*"version_id":"\([^"]*\)".*/\1/p' <<<"$import_response")"
[[ -n "$version_id" ]]

task_response="$(curl -fsS -H 'Content-Type: application/json' -H 'Idempotency-Key: smoke' --data "{\"version_id\":\"$version_id\"}" "http://127.0.0.1:18080/api/v1/search-tasks")"
[[ "$task_response" == *"task_id"* ]]
task_id="$(sed -n 's/.*"task_id":"\([^"]*\)".*/\1/p' <<<"$task_response")"
[[ -n "$task_id" ]]

candidates="$(curl -fsS "http://127.0.0.1:18080/api/v1/search-tasks/$task_id/candidates")"
[[ "$candidates" == *"ordered_candidates"* ]]
[[ "$candidates" == *"cand_"* ]]

events="$(curl -fsS "http://127.0.0.1:18080/api/v1/search-tasks/$task_id/export?kind=events")"
[[ "$events" == *"task_created"* ]]

echo "benzhi smoke ok"
