# CLAUDE.md

How to work on this repo is in [docs/development.md](docs/development.md). Read it first.

## Tests

- Which tests a change runs, and what runs before a merge, is in the guide under [Which tests a change runs](docs/development.md#which-tests-a-change-runs). Don't run more than it says.
- Before you write a test, read the `foreman:testing-method` skill.

## Real names

The runbooks use placeholders such as `<ssh-name>`. On the owner's Mac, `mcsctl config` prints the real values, and the compose file that it names has the rest. Use them in commands that you suggest or run, but never write them in this repo, which is public.
