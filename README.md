<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/hero-dark.svg"><img src="docs/images/hero-light.svg" alt="mc-managed: smooth, easy upgrades and automatic backups for a modded Minecraft server. An island under a glass dome." width="100%"></picture></p>

<p align="center"><b><a href="#play-on-a-server">Play</a></b> · <b><a href="#run-a-server">Run a server</a></b> · <b><a href="docs/guide/running-your-server.md">Day to day</a></b> · <b><a href="docs/design/README.md">How it works</a></b></p>

mc-managed upgrades a modded Minecraft server, and can undo the upgrade by bringing back the old version and the old world together. It also backs up the world every night, and starts each player's game with the versions that the server runs.

## An upgrade, and the way back

Take a server called Block Party, on Minecraft 1.21.11, that is moving to 26.4.1. The new version converts the world the first time it starts, and Minecraft can't convert it back. So `mcsctl release` shows what will change and asks, then stops the game and backs up the world before it changes anything:

```text
$ mcsctl release 26.4.1
This release changes on Block Party:
  Minecraft            1.21.11
                    -> 26.4.1
  …
Go ahead? The game stops for it. [y/N] y
Holding the game. If anyone is on, it warns them before it stops, so this can take a while.
The release 26.4.1-20261222-1645 is done, and the game is up.
```

(From this repo's tests, shortened.) A *release* is the exact versions of Minecraft, Fabric and every mod. If a mod isn't out for the new version yet, `mcsctl` names it and changes nothing.

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/undo-dark.svg"><img src="docs/images/undo-light.svg" alt="mcsctl release backs up the world, then upgrades it. mcsctl undo brings back the old version and that backup, without the windmill built since." width="720"></picture></p>

If the new version turns out badly, `mcsctl undo` goes back to the release before. **Everything played since the backup is lost**, so it shows the backup's time and asks first.

## Day to day

| Command | What it does |
|---|---|
| none | Every night, the game stops for a backup. Players see the date of the last one when they join |
| `mcsctl status` | Shows how the server is, and what needs attention |
| `mcsctl release 26.4.1` | Upgrades Minecraft, with the newest stable version of each mod for it |
| `mcsctl undo` | Brings back the release before, with its world |
| `mcplay` | Starts the game with the server's versions and the player's mods, and joins the server |

## What runs where

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/parts-dark.svg"><img src="docs/images/parts-light.svg" alt="mcsctl writes what the server runs in a private repo, and the server follows it. mcplay asks the game for its versions, then joins. mcs-guard backs up the world on the server, and mcsctl copies the backups elsewhere." width="720"></picture></p>

The game itself is the stock [itzg/minecraft-server](https://github.com/itzg/docker-minecraft-server) image, and this repo adds `mcs-guard`, `mcsctl` and `mcplay` around it.

`mcplay` starts the game with a *pack*, a player's choice of mods, shaders and resource packs. A pack is a set of files on each Mac, with one *set* for each Minecraft version. Claude Code can [make a set](docs/runbooks/client-packs.md) from a request such as "I want a set for a new pack, cosy, with shaders and a minimap", to try before keeping it.

Players need the set for a new version before `mcplay` will start their game on it, so it's best sent out before the upgrade. `mcsctl` warns of packs that aren't ready, but it only knows the packs on the owner's Mac.

## Where it fits, and where it doesn't

**The setup is narrow.** `mcsctl` and `mcplay` run only on a Mac, and the server is an x86-64 machine with Docker, running Fabric with mods from [Modrinth](https://modrinth.com). Setting it up takes ssh, git, [Doco-CD](https://github.com/kimdre/doco-cd) and a private repo that says what the server runs, started from [a sample](samples/infra-repo).

**Backups made before an upgrade are protected from the regular clean-up.** By default, that covers the last three for 30 days, and the newest for longer. A release to a Minecraft older than the one that last saved the world is refused.

**One kind of upgrade gets no backup:** one forced with `--accept-cut-stop`, to fix a game that keeps crashing.

## Play on a server

For a server that a friend runs, paste this into Terminal on a Mac:

```sh
curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcplay.sh | sh
```

It also takes [Prism Launcher](https://prismlauncher.org), signed in, and a pack's file from that friend. Add the file with `mcplay add <pack> <file>`, then type `mcplay`. [Set up a Mac that only plays](docs/runbooks/setup-play-only-mac.md) has each step.

## Run a server

To install both `mcsctl` and `mcplay`, paste this into Terminal:

```sh
curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcsctl.sh | sh
```

Then follow [Set up the server](docs/runbooks/setup-server.md), with an existing world or a new one. **For an existing world, make the first release the version it runs now, and upgrade after it**, because an undo can't go back past the first release. If only this Mac is new, follow [Set up a Mac](docs/runbooks/setup-mac.md) instead. The setup is done when `mcsctl status` shows the game up and nothing that needs attention. With the Distant Horizons mod, it warns "there is no terrain backup" until [the monthly job](docs/runbooks/setup-server.md#start-the-terrain-backup-by-hand) succeeds.

## Where to go next

| Task | Page |
|---|---|
| Look after a server | [Running your server](docs/guide/running-your-server.md) |
| Upgrade Minecraft, or change the mods | [Make a release](docs/runbooks/release.md) |
| Go back | [Undo a release](docs/runbooks/undo.md) |
| Get an older world back | [Restore a backup](docs/runbooks/restore.md) |
| Choose mods and shaders to play with | [Make a set for a pack](docs/runbooks/client-packs.md) |
| Change a password or key | [Rolling secrets](docs/runbooks/rolling-secrets.md) |
| Find out why something failed | [When something fails](docs/runbooks/README.md#when-something-fails) |

For trouble, see [a game that keeps crashing](docs/runbooks/crashing-game.md), [a game that stays stopped](docs/runbooks/stuck-hold.md), [a missing or damaged backup store](docs/runbooks/backup-store.md) and [a lost server](docs/runbooks/lost-host.md).

For how it works, start with [the whole system](docs/design/README.md), then [the host](docs/design/host.md), [`mcs-guard`](docs/design/mcs-guard.md), [`mcsctl`](docs/design/mcsctl.md), [`mcplay`](docs/design/launch.md) and [deployment](docs/design/deployment.md). To change the code, read [Developing mc-managed](docs/development.md).

[MIT licence](LICENSE). Not an official Minecraft product, and not associated with Mojang or Microsoft.
