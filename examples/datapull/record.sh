#!/bin/sh
# Records examples/datapull/run.jsonl and run.txt: pull.arv against the
# real GitHub API. Run it from the repository root. It needs a GitHub
# token in GITHUB_TOKEN; without one it asks the gh CLI for yours. The
# token goes to GitHub in a header and nowhere else: the log holds only
# its SHA-256, and this script checks that before it keeps the log.
#
#   sh examples/datapull/record.sh
#   bin/arv run --replay examples/datapull/run.jsonl examples/datapull/pull.arv
set -eu
make -s build
if [ -z "${GITHUB_TOKEN:-}" ]; then
  GITHUB_TOKEN=$(gh auth token)
fi
export GITHUB_TOKEN
mkdir -p examples/datapull/out
log=$(mktemp)
trap 'rm -f "$log"' EXIT
rm -f "$log"
bin/arv run --manifest --record "$log" examples/datapull/pull.arv > examples/datapull/run.txt
if grep -qF "$GITHUB_TOKEN" "$log" examples/datapull/run.txt; then
  echo "the token is in the log or the output: not keeping them" >&2
  rm -f examples/datapull/run.txt
  exit 1
fi
cp "$log" examples/datapull/run.jsonl
cat examples/datapull/run.txt
echo "recorded examples/datapull/run.jsonl ($(wc -c < examples/datapull/run.jsonl | tr -d ' ') bytes); the token is not in it"
