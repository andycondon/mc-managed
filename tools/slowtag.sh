#!/bin/sh
# slowtag.sh keeps the slow build tag and the *_slow_test.go name together. The
# linter can't see build tags, so .golangci.yml goes by the name. It fails, naming
# each file, when a *_slow_test.go file or a file in internal/slowtest lacks the
# tag, or a test file that has it is named otherwise. The tag comes first, and only
# && may follow it, since a file with `slow || darwin` builds without the tag.
cd "$(dirname "$0")/.." || exit 1
tagged='^//go:build slow( && [^|]*)?$'
bad=0
for f in $(find . -path './.*' -prune -o -name '*.go' -print); do
	case $f in
	./internal/slowtest/* | *_slow_test.go)
		grep -Eq "$tagged" "$f" || { echo "$f: needs the line //go:build slow"; bad=1; }
		;;
	*_test.go)
		if grep -Eq "$tagged" "$f"; then echo "$f: has the slow tag, so its name has to end in _slow_test.go"; bad=1; fi
		;;
	esac
done
exit "$bad"
