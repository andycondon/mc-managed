# Developing mc-managed

This is how to work on the two programs. `mcs-guard` looks after the world on the host, one job per run, in its own container. `mcsctl` runs on the owner's Mac, and is how they manage the server. It also runs on Macs that only play, to start the game.

## Where code goes

- `cmd/mcs-guard` and `cmd/mcsctl`: each program's `main`, and one thin file per command.
- `internal/guard`: the packages of `mcs-guard`.
- `internal/mcsctl`: the packages of `mcsctl`.
- Directly under `internal/`: what both programs use, such as the messages between them in `internal/wire`.
- `internal/runbooktest`: help for the tests that hold the runbooks, the design pages and the skills to the programs.
- `internal/slowtest`: help for the slow tests.
- `image/`: the `mcs-guard` image.
- `docs/design/`: what the system is and does, a page for each part.
- `docs/runbooks/`: what the owner does, and what each warning and failure means.
- `.claude/skills/`: the skills an agent in this repo follows for the owner, such as researching a set and handing it over as a file.
- `test/`: the tests of the repo as a whole, its image included.
- `tools/`: the scripts and pinned tools that the checks use.

Neither program uses the other's code. `make lint` fails on an import that does.

## How code is written

- **Name the domain first.** Write the types and what they can answer before the command that uses them.
- **`main` builds everything.** It reads the arguments, the environment and the clock, builds each adapter and passes them in. No package holds a client or a command of its own.
- **Commands stay thin.** A command reads its flags, calls the domain and prints the result.
- **The domain asks through small interfaces.** It declares what it needs in its own words, and an adapter answers. Only `internal/run` starts other programs.
- **Untyped data stays at the edges.** JSON, YAML and a program's output become typed values where they are read.
- **Every outside call has a limit,** a constant beside the code that uses it.
- **Errors are for people, and never leak.** Name the program and what it was doing, never its full command line, its environment or a file's contents.
- **A comment is true of the code as it is now.** Say what a thing is for, or how it differs from its neighbour.
- **The runbook has every message.** A new or reworded warning or failure needs its line in
  [the troubleshooting runbook](runbooks/troubleshooting.md), and `make test` names the ones
  that have none.
- **The design pages have every command.** A new or changed command, setting, default or warning goes
  on its [design page](design/README.md) too, and `make test` names those missing.

## Tests

The repo's test method is the `foreman:testing-method` skill. Read it before writing a test: it says which layer proves what, what to fake and which tests are slow.

A test that runs another program, a container, a server or the network is slow. It goes in a `*_slow_test.go` file that starts with `//go:build slow`. `make check` fails when a fast test runs a program, or when a file's name and tag disagree.

`internal/slowtest` helps slow tests, and doesn't build without the tag. Its `ResticOnPath` gives a package's tests the restic that `tools/restic/go.mod` pins, so restic needn't be installed. That version and the image's are raised together.

### Which tests a change runs

| When | Run |
|---|---|
| Every change | `go fmt ./...`, `make lint`, and only the changed packages' tests: `go test -tags slow` and those packages |
| A change that touches the image or the deploy | those, and the container tests: `go test -tags slow ./test` |
| Before a merge | `make check`, then the full suite: `make test-slow` |

- **The image** is `image/`, `.dockerignore`, `make image`, and the program inside it: `cmd/mcs-guard`, `internal/guard`, and the packages under `internal/` that they use.
- **The deploy** is how the host runs that image: its commands, settings, user and folders, and any Compose file here that a test starts.
- A change to `mcsctl` alone touches neither.
- **The checks** are `.golangci.yml`, `tools/` and the Makefile. Their tests are in `test/`, so a change to them runs `go test -tags slow -run 'Lint|Check' ./test`.

## What GitHub runs

`.github/workflows/ci.yml` runs `make check` and `make test-slow` on every pull request. For a version tag, such as `v0.1.0`, it runs them again, then builds the `mcs-guard` image and pushes it to GitHub's registry. The tag has to be on `main`. The run's summary shows the image's line for the infra repo.

## Commands

- `make build` puts both programs in `dist/`.
- `make image` builds the `mcs-guard` image. It needs Docker.
- `make lint` runs golangci-lint with the rules in `.golangci.yml`.
- `make check` runs every check but the slow tests: formatting, the slow tag, `go vet`, lint and the fast tests.
- `make test` runs the fast tests, and `make test-slow` the whole suite, the fast tests included. Both need `jq`, and end with the slowest tests. A fast test should take under a second, but none fails for being slow.

Go builds golangci-lint and restic from the versions pinned in `tools/go.mod` and `tools/restic/go.mod`, so neither has to be installed. The first run of each takes longer.

A `//nolint` needs its reason on the same line.
