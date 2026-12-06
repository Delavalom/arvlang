#!/usr/bin/env bash
# Regenerates examples/resume/run.jsonl: the log of run.sh's killed and
# resumed run. arv runs in a staging directory (STAGE, default
# /tmp/arv-record) laid out like the repo, so the log holds no path from
# your checkout. A log stores its cwd and absolute grants today, so it
# replays only from that directory:
#
#   examples/resume/record.sh
#   cd /tmp/arv-record && arv run --replay <repo>/examples/resume/run.jsonl examples/resume/research.arv
set -euo pipefail

REPO=$(cd "$(dirname "$0")/../.." && pwd)
STAGE=${STAGE:-/tmp/arv-record}
rm -rf "$STAGE/examples/resume"
mkdir -p "$STAGE/examples/resume"
cp -R "$REPO/examples/resume/research.arv" "$REPO/examples/resume/sources" "$STAGE/examples/resume/"
ROOT=$STAGE KEEP=$REPO/examples/resume/run.jsonl "$REPO/examples/resume/run.sh"
