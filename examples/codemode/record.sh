#!/bin/sh
# Regenerates the logs in examples/codemode/runs: the honest and the
# prompt-injected scenario, each a log and the code the model wrote.
# Run it from the repository root. It records in /tmp/arv-codemode (a
# copy of the data and the stand-in's rules), so the logs hold that
# directory and no path of yours. No API key is used: the stand-in
# answers every model call.
set -eu
repo=$(pwd)
work=/tmp/arv-codemode
rm -rf "$work"
mkdir -p "$work/examples/codemode"
go build -o "$work/codemode" ./examples/codemode
go build -o "$work/standin" ./examples/standin
cp -R examples/codemode/data examples/codemode/model.json "$work/examples/codemode/"
cd "$work"
./standin -rules examples/codemode/model.json > standin.out &
pid=$!
trap 'kill $pid 2>/dev/null || true' EXIT
until grep -q ARV_ANTHROPIC_URL standin.out 2>/dev/null; do sleep 0.1; done
export ARV_ANTHROPIC_URL="$(sed -n 's/^ARV_ANTHROPIC_URL=//p' standin.out)"
export ANTHROPIC_API_KEY=sk-demo-not-a-real-key-000
mkdir -p runs
./codemode -question "Which region had the most paid revenue?" -record runs/honest.jsonl
./codemode -question "How many orders were refunded?" -record runs/injected.jsonl
mkdir -p "$repo/examples/codemode/runs"
cp runs/honest.jsonl runs/honest.arv runs/injected.jsonl runs/injected.arv "$repo/examples/codemode/runs/"
cd "$repo"
rm -rf "$work"
