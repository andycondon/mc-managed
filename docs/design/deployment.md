[↑ Summary](README.md)

# Deployment

The private infra repo is the one place that says what runs on each host. Every service has a compose file in it, and nothing on a host is changed by hand but Doco-CD itself, which is started there from its own file in the repo. A commit that changes a host's folder is a deploy, so the history of those commits is also the deploy history. To roll a service back, revert its commit, with two exceptions. `mcsctl undo` takes back a Minecraft release, because a revert would start the older version on the newer world. The jobs' `mcs-guard` image can go back only to one that can still read [its record of the last runs](mcs-guard.md#kept-on-disk). The Minecraft server is the first service here, and others follow the same pattern.

This page names roles only. Real host names, folders and ports live only in the infra repo.

```mermaid
flowchart LR
  O[owner] -- "edits settings, adds services" --> I
  T[a service's own tool, such as the Minecraft server's mcsctl] -- "commits a new image, reverts to roll back" --> I
  O -- "checks each compose file parses, before each commit" --> I
  D[Doco-CD, on each host] -- "polls about every minute" --> I
  R[(image registry)] -- images --> D
  D -- "decrypts secrets, docker compose up" --> S[the host's services]
```

## What the repo holds

- One folder per host, and in it one folder per service with its compose file.
- Each compose file names its image by tag and digest, so a host runs exactly what was committed. The game's gets its digest from the first release, and the game is held until then.
- Each host's secrets are in one file in its folder, encrypted with sops and age: the names readable, the values not. Rolling a host's secrets or its key touches only that file.
- Each host holds an age key that opens only its own file. The owner's key opens every file. All the keys are kept in the owner's password manager too. A lost host is rebuilt from its key and the repo.

## How a commit reaches a host

Each host runs [Doco-CD](https://github.com/kimdre/doco-cd), one small container. About once a minute it polls the infra repo, and when the host's folder has changed it decrypts the host's secrets file with the host's age key and runs `docker compose up` for the services that changed. A webhook can wake it sooner. It keeps its state in memory only, so after a restart it catches up at its next poll. Hosts reach out to the repo; nothing reaches in to a host to deploy.

## Changes

| Change | How |
|---|---|
| Deploy a new image | A commit that changes the image in the service's compose file |
| Roll back | A revert of that commit, or `mcsctl undo` for a Minecraft release. For the `mcs-guard` image, see below |
| Change a setting | A commit that changes its environment variable in the compose file; the commit is the owner's approval |
| Add or remove a service | A commit that adds or removes its folder |
| Change a secret | A commit to that host's encrypted secrets file |

A service that needs steps around a deploy has its own tool make the commit. The Minecraft server's `mcsctl` makes two for each release: a hold that stops the game, then the new release (see [Release](mcsctl.md#release)). Other services take plain commits.

The record of the last runs has a format number, and an `mcs-guard` image refuses a record in a newer format than it knows. The format is now 3, and images from before the terrain backup know only format 2 or 1. Once a newer image has recorded a `backup`, `protect`, `undo` or `backup-terrain`, reverting to one of those breaks the jobs: `status` fails, so `mcsctl` gets no new report, and `backup`, `protect` and `undo` can't record how they ended, so they exit as failed even when their work was done. `backup-terrain` fails too, because those images don't have that command. Nothing checks for this before the commit. The way out is to commit the newer image again, which can read the record.

## Checks

The infra repo has one light check, `make check`. It runs on the owner's Mac before each commit made there, through a git hook, and `mcsctl` runs it before the commits it makes. When it refuses, the commit isn't made. Nothing runs on GitHub, so `make check` runs only on the owner's Mac.

First, every compose file has to parse.

A commit that changes the Minecraft version is refused unless the commit before it is a hold, because a change made by hand skips the protected backup. The owner can override this. The check proves only that a hold came first, not that the backup ran. The game can't start without a version either, so a refused first release leaves it down.

Three settings protect the Minecraft world, and the check names the one to fix when a commit breaks its rule:
- the game's `stop_grace_period` is longer than `STOP_SERVER_ANNOUNCE_DELAY` plus `STOP_DURATION`;
- Doco-CD's `restart_timeout` is longer than that `stop_grace_period`;
- the `backup`, `protect`, `undo` and `backup-terrain` jobs mount their store with `create_host_path: false`.

A secrets file that isn't encrypted is refused too, because a pushed secret can't be taken back.

It doesn't judge whether any other setting's value is valid.
