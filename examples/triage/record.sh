#!/bin/sh
# Records examples/triage/run.jsonl and run.txt: triage.arv against the
# real GitHub API (no token needed) and the stand-in model
# (examples/standin, rules in model.json), with no API key. Run it from
# the repository root. GitHub's issues change, so each recording differs.
#
#   sh examples/triage/record.sh
#   bin/arv run --replay examples/triage/run.jsonl examples/triage/triage.arv
set -eu
work=$(mktemp -d)
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; rm -rf "$work"' EXIT
make -s build
go build -o "$work/standin" ./examples/standin
"$work/standin" -rules examples/triage/model.json > "$work/url" &
pid=$!
until grep -q ARV_ANTHROPIC_URL "$work/url" 2>/dev/null; do sleep 0.1; done
mkdir -p examples/triage/out
rm -f examples/triage/run.jsonl
env $(cat "$work/url") ANTHROPIC_API_KEY=sk-demo-not-a-real-key-000 \
  bin/arv run --manifest --record examples/triage/run.jsonl examples/triage/triage.arv \
  | tee examples/triage/run.txt
echo "recorded examples/triage/run.jsonl ($(wc -c < examples/triage/run.jsonl | tr -d ' ') bytes)"
