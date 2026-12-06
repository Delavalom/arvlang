#!/bin/sh
# Regenerates examples/runbook/audit.jsonl: ops approves staging and
# refuses prod (answers-no-prod.txt). Run it from the repository root.
# It records in /tmp/arv-runbook; the log is portable and holds a hash of
# that directory, not the path.
set -eu
work=/tmp/arv-runbook
rm -rf "$work"
mkdir -p "$work"
go build -o "$work/runbook" ./examples/runbook
cp examples/runbook/answers-no-prod.txt "$work/answers.txt"
(cd "$work" && ./runbook -answers answers.txt -record audit.jsonl)
cp "$work/audit.jsonl" examples/runbook/audit.jsonl
rm -rf "$work"
