#!/usr/bin/env bash
# D3: a research agent killed with kill -9 in the middle of a run, then
# resumed from its log. Needs Go; no API key and no network: the model is
# examples/standin on 127.0.0.1.
#
#   examples/resume/run.sh
#
# The stand-in never answers request 4, so the kill always lands while
# that model call is in flight. Environment:
#   ROOT  the directory arv runs in (default: the repo root). It must hold
#         examples/resume/research.arv and examples/resume/sources.
#   WORK  where the binaries, the log and the outputs go (default: a temp dir)
#   KEEP  copy the finished log here (record.sh uses it)
set -euo pipefail

REPO=$(cd "$(dirname "$0")/../.." && pwd)
ROOT=${ROOT:-$REPO}
WORK=${WORK:-$(mktemp -d "${TMPDIR:-/tmp}/arv-resume.XXXXXX")}
mkdir -p "$WORK"
WORK=$(cd "$WORK" && pwd)
LOG=$WORK/run.jsonl
REQS=$WORK/requests.log
rm -f "$LOG" "$REQS"

(cd "$REPO" && go build -o "$WORK/arv" ./cmd/arv && go build -o "$WORK/standin" ./examples/standin)

GRANTS=(--allow llm=anthropic:claude-sonnet-5-5 --allow tool=list_sources --allow tool=read_source
	--allow fs_read=examples/resume/sources)
SCRIPT=examples/resume/research.arv
KEY=sk-demo-not-a-real-key-000

echo "== 1. Start the stand-in model. It will hold request 4."
"$WORK/standin" -rules "$REPO/examples/resume/model.json" -log "$REQS" -hang 4 >"$WORK/standin.url" 2>"$WORK/standin.err" &
STANDIN=$!
trap 'kill $STANDIN 2>/dev/null || true' EXIT
for _ in $(seq 600); do
	[ -s "$WORK/standin.url" ] && break
	sleep 0.05
done
URL=$(sed -n 's/^ARV_ANTHROPIC_URL=//p' "$WORK/standin.url")
[ -n "$URL" ] || { echo "run.sh: the stand-in did not start" >&2; cat "$WORK/standin.err" >&2; exit 1; }

# count KIND FILE: the effect records of that kind in a log (not the
# header, whose grants have kinds too).
count() { grep -c "^{\"task\":\"[^\"]*\",\"seq\":[0-9]*,\"kind\":\"$1\"" "$2" || true; }
# requests: the lines the stand-in has logged.
requests() { if [ -f "$REQS" ]; then wc -l <"$REQS" | tr -d ' '; else echo 0; fi; }

echo "== 2. Record the agent run."
(cd "$ROOT" && ARV_ANTHROPIC_URL=$URL ANTHROPIC_API_KEY=$KEY \
	exec "$WORK/arv" run --record "$LOG" --fsync "${GRANTS[@]}" "$SCRIPT" >"$WORK/killed.out" 2>&1) &
ARV=$!
for _ in $(seq 1200); do
	[ "$(requests)" -ge 4 ] && break
	sleep 0.05
done
[ "$(requests)" -ge 4 ] || { echo "run.sh: the stand-in never got request 4" >&2; exit 1; }

echo "== 3. The stand-in got request 4. kill -9 the run."
kill -9 "$ARV"
{ wait "$ARV"; } 2>/dev/null || true
echo "   it printed:           $(wc -c <"$WORK/killed.out" | tr -d ' ') bytes"
echo "   its log holds:        $(count llm "$LOG") model calls, $(count read_file "$LOG") tool reads"

echo "== 4. Resume from the log."
(cd "$ROOT" && ARV_ANTHROPIC_URL=$URL ANTHROPIC_API_KEY=$KEY \
	"$WORK/arv" run --resume "$LOG" "${GRANTS[@]}" "$SCRIPT") | tee "$WORK/resume.out"

echo "== 5. What the stand-in got."
sed 's/^/   /' "$REQS"
held=$(sed -n 's/^request 4 \(sha256=[0-9a-f]*\) .*/\1/p' "$REQS")
again=$(sed -n 's/^request 5 \(sha256=[0-9a-f]*\) .*/\1/p' "$REQS")
if [ -n "$held" ] && [ "$held" = "$again" ]; then
	echo "   request 5 is request 4 sent again, byte for byte ($held)."
else
	echo "   request 5 is not request 4 sent again."
fi

echo "== 6. The finished log."
reads=$(grep -o '"kind":"read_file","req":\["[^"]*"' "$LOG" | sed 's/.*\["//; s/"$//')
twice=$(echo "$reads" | sort | uniq -d)
echo "   model calls:          $(count llm "$LOG"); the stand-in got $(requests) requests (one sent twice: the call in flight)"
echo "   tool reads:           $(count read_file "$LOG"):" $(echo "$reads" | sed 's#.*/##')
echo "   read twice:           ${twice:-none}"

echo "== 7. Replay the finished log offline: no key, no model."
before=$(requests)
(cd "$ROOT" && env -u ARV_ANTHROPIC_URL -u ANTHROPIC_API_KEY \
	"$WORK/arv" run --replay "$LOG" "$SCRIPT" >"$WORK/replay.out" 2>"$WORK/replay.err")
if cmp -s "$WORK/resume.out" "$WORK/replay.out"; then
	echo "   the replay printed the same bytes as the resume."
else
	echo "   the replay printed something else."
fi
echo "   requests sent:        $(($(requests) - before))"

if [ -n "${KEEP:-}" ]; then
	cp "$LOG" "$KEEP"
	echo "log kept: $KEEP"
fi
