# mc-managed

Runs a Minecraft server with nightly backups, safe upgrades and one-command undo, all managed from your Mac.

The game itself runs on the stock [itzg/minecraft-server](https://github.com/itzg/docker-minecraft-server) image. This repo has the three programs that look after it:

- **`mcs-guard`** runs on the server. It backs up the world every night and before each upgrade, makes sure an upgrade is safe for the world, and puts the old world back when you undo one. Players see the date of the last backup when they join.
- **`mcsctl`** runs on your Mac. It upgrades the server, undoes an upgrade, shows how the server is doing, and keeps a second copy of the backups somewhere else.
- **`mcplay`** runs on any Mac that plays, yours or one that only plays. It starts your game with the server's versions and a pack's mods, and joins the server. It asks the game for those versions.

What runs on the server is written down in a separate, private infra repo. `mcsctl` commits changes there, and the server picks them up about a minute later. A pack says which mods, shaders and resource packs a game is started with. Packs are files on each Mac, and `mcplay add` adds one. The warning before an upgrade goes by the packs on the owner's Mac, those that `mcplay` keeps there.

## Play on a server

Paste this line into a terminal on a Mac to install `mcplay`. Pasting it again gets the newest release, and `mcplay` also keeps itself up to date as it starts a game.

```sh
curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcplay.sh | sh
```

- [Set up a Mac that only plays](docs/runbooks/setup-play-only-mac.md)

## Run a server

Paste this line into a terminal on a Mac to install `mcsctl`, and `mcplay` with it. Pasting it again gets the newest release.

```sh
curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcsctl.sh | sh
```

- [Set up the server](docs/runbooks/setup-server.md)
- [Set up a Mac](docs/runbooks/setup-mac.md)

## Day to day

- [Make a release](docs/runbooks/release.md): upgrade Minecraft or change the mods
- [Make a set for a pack](docs/runbooks/client-packs.md): a new pack, or a new Minecraft version
- [Undo a release](docs/runbooks/undo.md)
- [Restore a backup](docs/runbooks/restore.md)
- [Rolling secrets](docs/runbooks/rolling-secrets.md)

## When something goes wrong

- [Troubleshooting](docs/runbooks/troubleshooting.md): look up any message
- [A game that keeps crashing](docs/runbooks/crashing-game.md)
- [A stuck hold](docs/runbooks/stuck-hold.md): the game stays stopped after a release or undo
- [A lost host](docs/runbooks/lost-host.md): rebuild the server on a new machine

## How it works

- [The whole system](docs/design/README.md)
- [The host](docs/design/host.md)
- [mcs-guard](docs/design/mcs-guard.md)
- [mcsctl](docs/design/mcsctl.md)
- [Launch](docs/design/launch.md)
- [Deployment](docs/design/deployment.md)

## Work on the code

    make build    # put all three programs in dist/
    make check    # every check but the slow tests
    make test-slow    # the full test suite

[Developing mc-managed](docs/development.md) has the rest.

## Licence

[MIT](LICENSE)
