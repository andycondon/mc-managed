#!/bin/bash
# test.sh runs `go test` with the given arguments and prints what a plain run
# prints (a line per package, and the output of each test that didn't pass), then
# the five slowest tests against a soft budget of one second each. No test fails
# on the budget. It exits with go test's status. It needs jq.
set -u
command -v jq >/dev/null || { echo "tools/test.sh needs jq, to list the slowest tests" >&2; exit 1; }
out="$(mktemp)"
trap 'rm -f "$out"' EXIT
go test -json "$@" >"$out"
status=$?
jq -rj --slurp '
  def key: .Package + " " + (.Test // "");
  . as $all
  # A test still running when its package died has no event of its own that says so,
  # so this leaves out the tests that ended well, not all but the failed ones.
  | [$all[] | select((.Action == "pass" or .Action == "skip") and .Test) | key] as $ended
  | ($all[]
      | select((.Action == "output" or .Action == "build-output")
               and (.Test == null or (key | IN($ended[]) | not)))
      | .Output // empty | select(. != "PASS\n")),
    "\nSlowest tests (soft budget 1s each; none fails on it):\n",
    ([$all[] | select(.Action == "pass" and .Test)] | sort_by(-.Elapsed) | .[:5][]
      | "  \(.Elapsed)s  \(.Package | sub("^github.com/andycondon/mc-managed/"; ""))  \(.Test)\(if .Elapsed > 1 then "  (over budget)" else "" end)\n")
' "$out"
exit "$status"
