<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/hero-dark.svg"><img src="docs/images/hero-light.svg" alt="mc-managed: Upgrade the server. Keep the world. An island under a glass dome." width="100%"></picture></p>

<p align="center"><b><a href="#play-on-a-server">Play</a></b> · <b><a href="#run-a-server">Run a server</a></b> · <b><a href="docs/guide/running-your-server.md">Day to day</a></b> · <b><a href="docs/design/README.md">How it works</a></b></p>

A new Minecraft is out, and your friends want it tonight. But the world on your server has years of building in it. The new version converts that world the first time it starts, and nothing converts it back. So you put the upgrade off, again.

**mc-managed makes the upgrade one command, and going back another.** It backs up the world first, and starts each player's game with the server's versions.

## Go forward. Or go back.

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/undo-dark.svg"><img src="docs/images/undo-light.svg" alt="mcsctl release backs up the world, then upgrades it. mcsctl undo brings back the old version and that backup, without the windmill built since." width="720"></picture></p>

Each upgrade is a *release*: the exact versions of Minecraft, Fabric and every mod. You see what will change, and nothing changes until you say yes:

```text
$ mcsctl release 26.4.1
This release changes on Block Party:
  Minecraft            1.21.11
                    -> 26.4.1
  …
Go ahead? The game stops for it. [y/N] y
Holding the game. It warns the players and stops, so this can take a while.
The release 26.4.1-20261222-1645 is done, and the game is up.
```

(From this repo's tests, shortened.) If a mod isn't out for the new version yet, `mcsctl` names it and changes nothing.

An undo brings the old version and the old world back together. **Everything played since that backup is lost**, so `mcsctl` shows the backup's time and asks first.

## You type a line. It does the rest.

| You type | What you get |
|---|---|
| nothing | A backup every night, with the game stopped for it. Players see its date when they join |
| `mcsctl status` | How the server is, and what needs attention |
| `mcsctl release 26.4.1` | The new Minecraft, with the newest stable version of each mod for it |
| `mcsctl undo` | The release before, with its world |
| `mcplay` | Your game, with the server's versions and your mods, joining the server |

## What runs where

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/parts-dark.svg"><img src="docs/images/parts-light.svg" alt="mcsctl writes what the server runs in your private repo, and the server follows it. mcplay asks the game for its versions, then joins. mcs-guard backs up the world on the server, and mcsctl copies the backups elsewhere." width="720"></picture></p>

The game itself is the stock [itzg/minecraft-server](https://github.com/itzg/docker-minecraft-server) image. `mcs-guard`, `mcsctl` and `mcplay` are what this repo adds.

`mcplay` starts your game with a *pack*: your choice of mods, shaders and resource packs. Packs are files on each Mac: one *set* per Minecraft version, and `mcplay add` adds one. You [make a set](docs/runbooks/client-packs.md) by asking Claude Code, such as "I want a set for a new pack, cosy, with shaders and a minimap", and try it before you keep it.

Until your friends add the set for a new version, `mcplay` won't start their game, so send it before you upgrade. `mcsctl` warns of packs that aren't ready, but only goes by the packs on the owner's Mac.

## Isn't a nightly backup enough?

A schedule doesn't know that you're about to upgrade:

| | A nightly backup | mc-managed |
|---|---|---|
| **Before an upgrade** | You remember to make one | It makes one, and keeps it from being cleaned up |
| **Going back** | You find the matching versions and mods | One command brings back both |
| **A world from a newer Minecraft** | The older version opens it anyway | The release is refused |

By default, the last three of those backups are kept for 30 days, and the newest for longer. An upgrade that you force with `--accept-cut-stop`, to fix a game that keeps crashing, gets no backup.

**It isn't for everyone.** `mcsctl` and `mcplay` run only on a Mac. The server is your own x86-64 machine with Docker, running Fabric with mods from [Modrinth](https://modrinth.com). The setup takes ssh, git, [Doco-CD](https://github.com/kimdre/doco-cd) and a private repo that says what the server runs. You write that repo yourself, from a sample of the game's part.

## Play on a server

Does a friend run the server? Paste this into Terminal on your Mac:

```sh
curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcplay.sh | sh
```

You also need [Prism Launcher](https://prismlauncher.org), signed in, and a pack's file from your friend. Add it with `mcplay add <pack> <file>`, then type `mcplay`. [Set up a Mac that only plays](docs/runbooks/setup-play-only-mac.md) has each step.

## Run a server

For both `mcsctl` and `mcplay`, paste this into Terminal:

```sh
curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcsctl.sh | sh
```

Then follow [Set up the server](docs/runbooks/setup-server.md), with a world you already have or a new one. **Make your first release the version that world runs now, and upgrade after it**, because an undo can't go back past the first release. If only this Mac is new, follow [Set up a Mac](docs/runbooks/setup-mac.md) instead. You're done when `mcsctl status` shows the game up and nothing that needs attention.

## Where to go next

| What you want to do | Page |
|---|---|
| Look after your server | [Running your server](docs/guide/running-your-server.md) |
| Upgrade Minecraft, or change the mods | [Make a release](docs/runbooks/release.md) |
| Go back | [Undo a release](docs/runbooks/undo.md) |
| Get an older world back | [Restore a backup](docs/runbooks/restore.md) |
| Choose mods and shaders to play with | [Make a set for a pack](docs/runbooks/client-packs.md) |
| Change a password or key | [Rolling secrets](docs/runbooks/rolling-secrets.md) |
| Look up a message | [Troubleshooting](docs/runbooks/troubleshooting.md) |

In trouble? See [a game that keeps crashing](docs/runbooks/crashing-game.md), [a game that stays stopped](docs/runbooks/stuck-hold.md) and [a lost server](docs/runbooks/lost-host.md).

For how it works, start with [the whole system](docs/design/README.md), then [the host](docs/design/host.md), [`mcs-guard`](docs/design/mcs-guard.md), [`mcsctl`](docs/design/mcsctl.md), [`mcplay`](docs/design/launch.md) and [deployment](docs/design/deployment.md). To change the code, read [Developing mc-managed](docs/development.md).

[MIT licence](LICENSE). Not an official Minecraft product, and not associated with Mojang or Microsoft.
