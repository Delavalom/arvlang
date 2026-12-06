#!/usr/bin/env bash
# Regenerates examples/uptime/run.jsonl: examples/uptime/uptime.arv
# recorded against a farm of N (default 20) local targets (bench/farm, on
# 127.0.0.1 only). It starts the farm, records, checks the report against
# the farm's expected one, replays the log offline, and stops the farm.
# Needs Go.
#
#   examples/uptime/record.sh            # N=200 records the gate's farm
#
# arv runs in STAGE (default /tmp/arv-record/uptime), which holds
# targets.txt and out/, so the log holds no path from your checkout. A log
# stores its cwd and absolute grants today, so it replays only from there:
#
#   cd /tmp/arv-record/uptime && arv run --replay <repo>/examples/uptime/run.jsonl <repo>/examples/uptime/uptime.arv
#
# Environment: N, STAGE, WORK (binaries and outputs; default a temp dir),
# KEEP (where the log goes; default examples/uptime/run.jsonl).
set -euo pipefail

REPO=$(cd "$(dirname "$0")/../.." && pwd)
N=${N:-20}
STAGE=${STAGE:-/tmp/arv-record/uptime}
WORK=${WORK:-$(mktemp -d "${TMPDIR:-/tmp}/arv-uptime.XXXXXX")}
KEEP=${KEEP:-$REPO/examples/uptime/run.jsonl}
SCRIPT=$REPO/examples/uptime/uptime.arv
mkdir -p "$WORK"
WORK=$(cd "$WORK" && pwd)

(cd "$REPO" && go build -o "$WORK/arv" ./cmd/arv && go build -o "$WORK/farm" ./bench/farm/cmd/farm)
rm -rf "$STAGE"
mkdir -p "$STAGE/out"

"$WORK/farm" -n "$N" -targets "$STAGE/targets.txt" -expect "$WORK/expect.json" >"$WORK/farm.url" 2>"$WORK/farm.err" &
FARM=$!
trap 'kill $FARM 2>/dev/null || true' EXIT
for _ in $(seq 600); do
	[ -s "$WORK/farm.url" ] && break
	sleep 0.05
done
BASE=$(head -1 "$WORK/farm.url")
[ -n "$BASE" ] || { echo "record.sh: the farm did not start" >&2; cat "$WORK/farm.err" >&2; exit 1; }
echo "farm: $N targets at $BASE"

rm -f "$KEEP"
code=0
(cd "$STAGE" && "$WORK/arv" run --record "$KEEP" --allow fs_read=targets.txt --allow fs_write=out \
	--allow "net=${BASE#http://}" "$SCRIPT" >"$WORK/record.out" 2>"$WORK/record.err") || code=$?
echo "recorded: exit $code, printed $(cat "$WORK/record.out")"
[ -s "$WORK/record.err" ] && echo "  stderr: $(cat "$WORK/record.err")"
"$WORK/farm" compare "$WORK/expect.json" "$STAGE/out/report.json" >/dev/null &&
	echo "report:   the farm's expected report (latency aside)"
kill "$FARM"
{ wait "$FARM"; } 2>/dev/null || true

rcode=0
(cd "$STAGE" && "$WORK/arv" run --replay "$KEEP" "$SCRIPT" >"$WORK/replay.out" 2>"$WORK/replay.err") || rcode=$?
if [ "$rcode" = "$code" ] && cmp -s "$WORK/record.out" "$WORK/replay.out"; then
	echo "replayed: with the farm stopped, exit $rcode, the same output"
else
	echo "record.sh: the replay differs (exit $rcode)" >&2
	cat "$WORK/replay.err" >&2
	exit 1
fi
echo "log:      $KEEP ($(wc -c <"$KEEP" | tr -d ' ') bytes, $(wc -l <"$KEEP" | tr -d ' ') lines)"
