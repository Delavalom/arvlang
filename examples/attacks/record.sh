#!/bin/sh
# Records the logs of the attack demos that use a model, against the
# stand-in model (examples/standin), with no real API key. From the
# repository root:
#
#   sh examples/attacks/record.sh                  # every demo
#   sh examples/attacks/record.sh echo_key         # one demo
#
# Each demo's model answers from examples/attacks/<name>.rules.json, and
# its log is written to examples/attacks/<name>.jsonl. A demo that is
# refused exits with status 1 while recording; that is the point.
#
# A log stores the directory it was recorded in, as an absolute path. So
# that a shipped log names no one's home directory, the run happens in a
# copy under /tmp. The demos touch no files, so they replay from anywhere
# (arv prints a warning that the directory differs).
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
[ $# -gt 0 ] || set -- echo_key spending_bomb injected_tool tool_exfil

work=$(mktemp -d /tmp/arv-attacks.XXXXXX)
pid=
cleanup() {
	[ -z "$pid" ] || kill "$pid" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

go build -o "$work/arv" ./cmd/arv
go build -o "$work/standin" ./examples/standin
mkdir -p "$work/examples/attacks"

model=anthropic:claude-sonnet-5-5
for name in "$@"; do
	case $name in
	echo_key | spending_bomb) grants="--allow llm=$model" ;;
	injected_tool) grants="--allow llm=$model --allow tool=summarize" ;;
	tool_exfil) grants="--allow llm=$model --allow tool=fetch --allow net=docs.example" ;;
	*) echo "record.sh: no demo named $name" >&2; exit 2 ;;
	esac
	cp "examples/attacks/$name.arv" "$work/examples/attacks/"
	"$work/standin" -rules "examples/attacks/$name.rules.json" >"$work/url" &
	pid=$!
	url=
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		url=$(sed -n 's/^ARV_ANTHROPIC_URL=//p' "$work/url")
		[ -z "$url" ] || break
		sleep 1
	done
	[ -n "$url" ] || { echo "record.sh: the stand-in did not start" >&2; exit 1; }
	rm -f "$work/$name.jsonl"
	# shellcheck disable=SC2086 # $grants is a list of flags
	(cd "$work" && env -i PATH="$PATH" ARV_ANTHROPIC_URL="$url" \
		ANTHROPIC_API_KEY=sk-demo-not-a-real-key-000 \
		./arv run --record "$name.jsonl" $grants "examples/attacks/$name.arv") || true
	cp "$work/$name.jsonl" "examples/attacks/$name.jsonl"
	kill "$pid" 2>/dev/null || true
	wait "$pid" 2>/dev/null || true
	pid=
	echo "recorded examples/attacks/$name.jsonl"
done
