# build puts the three programs, mcs-guard, mcsctl and mcplay, in dist/.
# release-files puts the files of a release of VERSION, and nothing else, in
# $(DIST)/release: mcplay and mcsctl for each kind of Mac, built on any machine,
# their checksums and the install scripts. It publishes nothing. It marks those
# programs as a release's with main.released, and only a marked one updates
# itself. build marks none, whatever the version, so what it makes counts as
# built by hand.
# image builds the mcs-guard image for the host, linux/amd64, on any machine
# with Docker.
# lint runs the linter with .golangci.yml's rules, over the fast code, then over
# the slow tests too, and then over all that is built for Linux, where mcs-guard
# runs. That last one asks go tool for the linter's path, since GOOS=linux go tool
# would build a linter for Linux. It turns cgo off, as the image's build does,
# since Go turns it on wherever CC is set and there is no C compiler for Linux.
# check is every check but the slow tests: formatting, the slow tag, go vet, lint
# and the fast tests.
# test runs the fast tests: no container, no real restic, no network.
# test-slow runs the whole suite, the tests with the slow build tag included.
# Both list the slowest tests, against a budget of a second that fails nothing.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DIST ?= dist
IMAGE ?= mcs-guard:$(VERSION)
LINT = go tool -modfile=tools/go.mod golangci-lint run

.PHONY: build release-files image lint check test test-slow
build:
	go build -trimpath -ldflags "-X main.version=$(VERSION)" -o "$(DIST)/" ./...

release-files:
	rm -rf "$(DIST)/release"
	mkdir -p "$(DIST)/release"
	for program in mcplay mcsctl; do \
		for chip in arm64 amd64; do \
			CGO_ENABLED=0 GOOS=darwin GOARCH=$$chip go build -trimpath -ldflags "-X main.version=$(VERSION) -X main.released=yes" \
				-o "$(DIST)/release/$$program-darwin-$$chip" ./cmd/$$program || exit 1; \
		done; \
	done
	cp install/install-mcplay.sh install/install-mcsctl.sh "$(DIST)/release/"
	cd "$(DIST)/release" && shasum -a 256 mcplay-darwin-* mcsctl-darwin-* >checksums.txt

image:
	docker build --platform linux/amd64 -f image/Dockerfile --build-arg VERSION="$(VERSION)" -t "$(IMAGE)" .

lint:
	$(LINT)
	$(LINT) --build-tags slow
	CGO_ENABLED=0 GOOS=linux "$$(go tool -modfile=tools/go.mod -n golangci-lint)" run --build-tags slow

check:
	@out="$$(gofmt -l cmd internal test)" || exit 1; \
	if [ -n "$$out" ]; then echo "these files need go fmt:"; echo "$$out"; exit 1; fi
	tools/slowtag.sh
	go vet ./...
	go vet -tags slow ./...
	$(MAKE) --no-print-directory lint
	$(MAKE) --no-print-directory test

test:
	tools/test.sh -race -timeout 2m ./...

test-slow:
	tools/test.sh -tags slow -count=1 -timeout 10m ./...
