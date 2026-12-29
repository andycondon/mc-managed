# Developing mc-managed

This is how to work on the three programs. `mcs-guard` looks after the world on the host, one job per run, in its own container. `mcsctl` is the owner's: it runs on their Mac, and is how they manage the server. `mcplay` runs on any Mac that plays: it starts the game, and adds and tries sets.

## Where code goes

- `cmd/mcs-guard`, `cmd/mcsctl` and `cmd/mcplay`: each program's `main`, and one thin file per command.
- `internal/guard`: the packages of `mcs-guard`.
- `internal/mcsctl`: the packages of `mcsctl`.
- `internal/mcplay`: the packages of `mcplay`.
- Directly under `internal/`: what more than one program uses, such as the messages between them in `internal/wire`.
- `internal/slowtest`: help for the slow tests.
- `image/`: the `mcs-guard` image.
- `install/`: the scripts that install `mcplay` and `mcsctl` from a release.
- `docs/design/`: what the system is and does, a page for each part.
- `docs/guide/`: how the owner looks after a server from day to day.
- `docs/images/`: the README's pictures, which `tools/pictures.py` draws in a light and a dark version. Change the script, never a picture.
- `docs/runbooks/`: what the owner does, and a friend who only plays, and the problems that take more than their message says. Its `README.md` has what the pages share.
- `.claude/skills/`: the skills an agent in this repo follows for the owner, such as researching a set and handing it over as a file.
- `samples/infra-repo/`: the infra repo that a new owner starts from.
- `test/`: the tests of the repo as a whole, its image included.
- `tools/`: the scripts and pinned tools that the checks use, and the script that draws the README's pictures.

No program uses another's code. `make lint` fails on an import that does.

## How code is written

- **Name the domain first.** Write the types and what they can answer before the command that uses them.
- **`main` builds everything.** It reads the arguments, the environment and the clock, builds each adapter and passes them in. No package holds a client or a command of its own.
- **Commands stay thin.** A command reads its flags, calls the domain and prints the result. `make lint`
  holds part of this: a command's own code can't use the constants of `internal/wire` for a job's
  outcome, a job's failure or the game's state, or `infra.Pin`, which makes the pinned values, or
  `infra.Settings`, which gives a job's settings by name. Any other decision in a command is left to
  review.
- **The domain asks through small interfaces.** It declares what it needs in its own words, and an adapter answers. Only `internal/run` starts other programs.
- **Untyped data stays at the edges.** JSON, YAML and a program's output become typed values where they are read. In `mcsctl`, only `internal/mcsctl/infra` handles the compose file's text and its settings' names, and a sentence for the owner may name a setting.
- **Every outside call has a limit,** a constant beside the code that uses it.
- **Errors are for people, and never leak.** Name the program and what it was doing, never its full command line, its environment or a file's contents.
- **A comment is true of the code as it is now.** Say what a thing is for, or how it differs from its neighbour.
- **A message says what to do.** Each warning and failure tells its reader what went wrong, what state
  things are left in when that isn't plain (was anything changed, is the game held), and what to do next, with the
  command when there is one. It warns of a step that could lose the world or a backup. Read it with
  what it is wrapped in, as the reader sees it. The join message is for players, so advice for the owner on
  `mcs-guard`'s warnings is in `mcsctl`. Only a problem that takes several steps or some judgment also gets steps in
  a [runbook](runbooks/README.md), and the message then names that page.
- **The design pages have every command.** A new or changed command, setting, default or warning goes
  on its [design page](design/README.md) too.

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
- A change to `mcsctl` or `mcplay` alone touches neither.
- **The checks** are `.golangci.yml`, `tools/` without `pictures.py`, and the Makefile, all but `make release-files`. Their tests are in `test/`, so a change to them runs `go test -tags slow -run 'Lint|Check' ./test`.
- **The release's files** come from `make release-files` and `install/`. Their tests are in `test/` too, so a change to either runs `go test -tags slow -run 'Release|Install|Readme' ./test`.

### The mcs-guard on the server

`mcsctl` updates itself, but `mcs-guard` stays pinned on the server until the owner moves it. So a new `mcsctl` has to work with the older one there.

The tests in `cmd/mcsctl` whose names start with `TestOlderGuard` hold that, over the older one's messages, frozen in `cmd/mcsctl/testdata/older-guard/`, and a stand-in for it in `cmd/mcsctl/older_guard_test.go`. `make check` runs them, so they run before every release. When one fails, the `mcs-guard` on the server wouldn't work with this `mcsctl`: put the change right, not the frozen files.

- **When a message changes,** raise its format number, as `internal/wire` says, and leave the older files and the stand-in alone.
  - `mcsctl` goes on reading a `Status` in the older format. It can do without what is new in it, and still knows every field and word the older one writes.
  - `mcsctl` goes on writing `Copied`, and the settings it gives a job, in the way the older one reads, format number included, for as long as the server has it.
- **When a new `mcs-guard` is released,** change nothing in the test yet: the server still has the older one. Once the owner has moved the server to the new one, put its messages, and what it reads, in the place of the older one's, and say in the stand-in's comment which version it is. Only then can `mcsctl` drop what was there for the older one.

The one the test stands for now is the `mcs-guard` from before the first version tag.

## What GitHub runs

`.github/workflows/ci.yml` runs `make check` and `make test-slow` on every pull request. For a version tag, such as `v0.1.0`, it runs them again. When every one passes and the tagged commit is on `main`, it does two things, neither waiting for the other:

- It builds the `mcs-guard` image and pushes it to GitHub's registry. The run's summary shows the image's line for the infra repo.
- It publishes [the release](#what-a-release-holds) as the newest one, whole or not at all.

A pull request or a merge to `main` publishes nothing.

### Cut a release

Only the maintainer can do this. Tag `main` with a version that starts with a `v`:

```sh
git fetch origin
git tag <version> origin/main
git push origin <version>
```

It is out when [the releases page](https://github.com/andycondon/mc-managed/releases) shows the version as the latest. The README's install lines then take it, and installed programs update to it. Then put the new image's line in `samples/infra-repo/server/minecraft/compose.yaml`. Every tag that starts with `v` is published this way, so don't push one to try something out.

If the run fails, open it on GitHub:

- **A check failed, or the tag isn't on `main`:** nothing was published. Fix that on `main`, and push a new version.
- **A job failed for a passing reason:** run it again from the run's page. The image and the release are separate jobs, so one can be out when the other failed.
- **A newer version is already out:** don't run an old version's `release` job again. It would make the old one the latest.

## What a release holds

A release on GitHub holds these files, and no others are needed to install from it:

- `mcplay-darwin-arm64`, `mcplay-darwin-amd64`, `mcsctl-darwin-arm64` and `mcsctl-darwin-amd64`: the programs themselves, not archives. `arm64` is for an Apple chip and `amd64` for an Intel one.
- `checksums.txt`: a line for each of those programs as `shasum -a 256` prints it: 64 small hex digits, two spaces, the file's name.
- `install-mcplay.sh` and `install-mcsctl.sh`: the scripts in `install/`. The first installs `mcplay`, and the second `mcsctl` and `mcplay`. They differ only in the programs they name.

The files of the newest release are at `https://github.com/andycondon/mc-managed/releases/latest/download/<file>`. `MC_MANAGED_RELEASE` gives the scripts, and `update` in the two programs, `mcsctl watch` and a start of a game by `mcplay`, another address for all before `/<file>`, for a stand-in release. An update reads the newest version from where `/checksums.txt` leads, so a stand-in has to answer it with a redirect to `.../download/<version>/checksums.txt`, as GitHub does.

`make release-files VERSION=v0.1.0` makes these files, for that version, in `dist/release`, on a Mac or on Linux. It publishes nothing.

It also marks the programs as a release's, and only a marked one updates itself with `mcplay update` or `mcsctl update`. A marked `mcsctl` also updates itself in its hourly job, and a marked `mcplay` as it starts a game. `make build` marks none, whatever the version, so don't hand out what it makes.

## Commands

- `make build` puts the three programs in `dist/`.
- `make release-files VERSION=v0.1.0` puts [the files of a release](#what-a-release-holds) in `dist/release`.
- `make image` builds the `mcs-guard` image. It needs Docker.
- `make lint` runs golangci-lint with the rules in `.golangci.yml`.
- `make check` runs every check but the slow tests: formatting, the slow tag, `go vet`, lint and the fast tests.
- `make test` runs the fast tests, and `make test-slow` the whole suite, the fast tests included. Both need `jq`, and end with the slowest tests. A fast test should take under a second, but none fails for being slow.

With [Nix](https://nixos.org), `nix develop` opens a shell with Go and everything else these need but Docker, which has to be running for the slow tests. `flake.nix` lists what is in it. Nix is optional: any recent Go, make, git and jq do as well.

Go builds golangci-lint and restic from the versions pinned in `tools/go.mod` and `tools/restic/go.mod`, so neither has to be installed. The first run of each takes longer.

A `//nolint` needs its reason on the same line. An exception goes at the end of the line it is for: on a line of its own it covers the whole statement below.
