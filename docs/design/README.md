# The whole system

The game runs on the stock `itzg/minecraft-server` image. That image downloads Minecraft, Fabric and the mods, warns players and saves the world before a stop, and reports whether the game is healthy. Docker Compose runs it on the host, and Doco-CD deploys it from the infra repo.

Three small programs of ours do what itzg doesn't:

- **`mcs-guard`** runs on the host as Doco-CD jobs: one-shot containers that Doco-CD starts on a schedule or on request. It backs up the world every night and before every release, checks the world before a release, and puts the old world back on an undo. Its image holds only `mcs-guard`, restic and restic's licence. GitHub builds it from a version tag and pushes it to its registry, and the compose file pins it by digest.
- **`mcsctl`** runs on the owner's Mac. It writes new releases into the infra repo, undoes them, and copies backups offsite. When something needs attention, it says so before it acts, and refuses to do anything that would make matters worse. Players see the same warnings in a message when they join. Nothing else sends a notification.
- **[`mcplay`](launch.md)** runs on any Mac that plays: the owner's, and a Mac that only plays. It asks the game what the server runs, starts it with those versions and a pack's mods, and joins the server. Unlike `mcsctl`, it doesn't show the host's warnings first, and commits nothing.

The compose file pins the exact versions of Minecraft, Fabric and the mods. Together those pins are a [release](host.md#the-release). `mcsctl release` and `mcsctl undo` also write the Fabric loader and mod versions into the second line of the server's description, and `mcplay` reads them from the game. itzg downloads Minecraft when the game starts, so we never publish any of Minecraft's own files.

A release or an undo works on the world while the game is on [hold](host.md#the-hold): one commit stops the game, and a later one lets it start again. Because that work is finished before the game starts, nothing of ours has to run at a start.

Above all, nothing here may damage or lose the world. The [rules](#rules-that-protect-the-world) at the end of this page are there to make sure of that.

The design pages are:
1. **Summary** (this page): the operations, the parts, the messages between them, and the rules.
2. **[The host](host.md)**: the compose project, the hold, what itzg and Doco-CD do in it, and their settings.
3. **[mcs-guard](mcs-guard.md)**: the jobs: backups, the check before a release, and undo.
4. **[mcsctl](mcsctl.md)**: releases, undo, the offsite copy, and warnings before acting.
5. **[Launch](launch.md)**: how `mcplay` starts the game on a Mac with the server's versions and a pack's mods, and joins the server.
6. **[Deployment](deployment.md)**: how a commit in the infra repo reaches the host.

## Operations

| Operation | What it is | Done by |
|---|---|---|
| Start | Doco-CD starts the game, after a deploy, a reboot or a crash. Nothing of ours runs first | Doco-CD, then itzg |
| Backup | Nightly by default, or when the owner asks: the game is stopped with a chat warning, backed up, and started again | `backup` job |
| Offsite copy | Copies new backups from the host's store into the offsite store, such as a folder in the owner's iCloud Drive. The host never needs the owner's cloud account | `mcsctl` |
| Release | Pins a Minecraft version, its Fabric loader, its Java image and each mod, and checks the mods' licences. Then it holds the game, has the world checked and a protected backup taken, and commits the release, with its versions in the server's description and the hold lifted. No backup is taken when there is no world yet, or when the owner accepted a stop that was cut short. On a new Minecraft version it is an upgrade: the new version converts the world at its first start | `mcsctl`, `protect` job |
| Undo | A last resort. Goes back one release, or to an older one that still has a protected backup: holds the game, puts that backup in the world's place, and commits the old release, with its versions in the server's description and the hold lifted. **Everything played since that backup is lost** | `mcsctl`, `undo` job |
| Restore | Restores a chosen backup into a new folder beside the world. Swapping it in is done by hand | `mcs-guard`, by hand |
| Launch | Reads the server's versions from the game, brings a player's game in line with them and a [pack](launch.md#packs-and-sets), starts it and joins the server | `mcplay`, Prism Launcher |

## The whole system

```mermaid
flowchart LR
  subgraph owner[owner's Mac]
    C[mcsctl]
  end
  subgraph host[host]
    D[Doco-CD]
    G[mcs-guard jobs]
    M[itzg minecraft-server]
    S[(backup store)]
  end
  subgraph player["a Mac that plays, the owner's too"]
    F[(packs folder)]
    L[mcplay]
    PL[Prism Launcher]
    J[Minecraft]
  end
  I[(infra repo: compose file)]
  R[(registries: images of itzg and mcs-guard)]
  P[(Mojang, Fabric, Modrinth)]
  K[(offsite store)]
  C -- "release, hold, undo: commits pins and versions" --> I
  I -- "polled" --> D
  D -- "deploys, holds, restarts" --> M
  D -- "runs on schedule or on request" --> G
  G -- "backs up, trims, restores" --> S
  M -- "downloads at start" --> P
  R -- images --> host
  C -- "ssh: start a job, see what's running" --> D
  G -- "Status, through the exchange folder" --> C
  G -- "pings, updates the join message" --> M
  C -- "restic copy: reads over sftp" --> S
  C -- "writes, e.g. a synced iCloud folder" --> K
  M -- "versions, when asked" --> L
  F -- "sets" --> L
  F -- "packs with no set, for a release's warning" --> C
  P -- "files from Modrinth" --> L
  L -- "puts the files in, starts the game" --> PL
  PL -- "starts" --> J
  J -- "joins the server" --> M
```

How a commit in the infra repo reaches the host is covered in [Deployment](deployment.md).

## What we build, and why itzg doesn't

| Piece | Why it's ours |
|---|---|
| Version check before a release | itzg opens whatever world is in `/data`. Nothing in it reads the world's version or refuses a newer one, and Minecraft itself opens a newer world and reports healthy |
| Backup before every release | itzg and mc-backup back up on a schedule. Neither knows a release is about to happen |
| The protected backups | restic keeps tagged snapshots, but nothing tags the backup before a release or takes the tag off when it is no longer needed |
| Undo | Puts back a world and a release together; no tool does both |
| Release pinning with a licence check | itzg resolves mods at each start; a release resolves them once, writes them down, and checks them against a licence list |
| Offsite copy | Runs on the owner's Mac, which the host can't reach |
| Join message and warnings | itzg's `RCON_CMDS_ON_CONNECT` runs only fixed commands, so a line giving the dates of the last backup and offsite copy and what needs attention has to be written by us. Its webhook covers only start, stop and failure |

## What crosses between the programs

`mcsctl` reaches the host only over ssh, and only for Doco-CD's API, the [exchange folder](host.md#the-exchange-folder) and the backup store. It uses no Docker there. [`mcplay`](launch.md) is the exception: it asks the game at its address, as a player's game does.

`mcsctl` and `mcplay` pass each other no message, but two things link them. `mcsctl release` reads the [packs](launch.md#packs-and-sets) that `mcplay` keeps on the same Mac, only to [warn of those](mcsctl.md#release) with no set for the new version (`internal/packfiles`). And `mcplay` reads the [versions line](host.md#the-release) that `mcsctl` writes into the server's description, [by asking the game](launch.md#where-the-versions-come-from).

`mcs-guard` and `mcsctl` share only these messages, defined once in the shared package `internal/wire`, each with a format number:

| Message | Programs | When | Carries |
|---|---|---|---|
| `Status` | `mcs-guard` → `mcsctl` | when `mcsctl` asks | how the game, the world and the backups are, and the warnings (see [Status](mcs-guard.md#status)) |
| `Copied` | `mcsctl` → `mcs-guard` | after each offsite copy | the newest offsite copy |

The release a job works on reaches it in the hold commit, not in a message.

## Rules that protect the world

- Nothing of ours runs on the host when the game starts. A start, a reboot or a crash restart takes no backup and runs no check.
- A release or undo is committed only after its job succeeds and names that same release or undo. Otherwise the current release comes back. The game stays held only when starting it may not be safe: an undo failed partway, nobody can say how the job went, or `mcsctl` was stopped before it was done. Then the owner runs the same command again to finish the work, or lifts the hold by hand. [Running a job](mcsctl.md#running-a-job) has every case.
- No release goes onto a world saved by a newer Minecraft, or one whose version can't be read.
- A world is backed up only after a clean stop, so every backup is a good one. To get a fix to a game that crashed, the owner can accept a stop that was cut short. That release takes no backup.
- Before every other release, the world is backed up, unless there is no world yet. By default the last three releases' backups are protected, for 30 days, and the newest for as long as it is the newest. No trim removes a protected one.
- A hold lives in the infra repo, and only a commit lifts it. A stop by hand isn't a hold: Doco-CD starts the game again at its next poll.
- A missing backup store, on the host or offsite, is an error. Nothing creates a new store in its place.
- An undo leaves the current world whole and in place until the old one is fully restored beside it, then swaps them. The current world is set aside, not removed.
- A bad value for one of `mcs-guard`'s, `mcsctl`'s or `mcplay`'s own settings stops `mcs-guard` at start, and each command of the other two that runs on those settings, naming the setting. `config set`, `update` and `mcplay add` go ahead despite a bad value, and `config` shows every setting and then fails, naming the bad one. A launch and `mcsctl watch` update their program first. Settings of itzg's or Doco-CD's aren't checked.

## Diagram key

In the class diagrams, `-->` holds (a field), or writes when labelled; `..>` builds or calls; `o--` contains. A box that says "see …" is drawn in full on that page.

---

Next: [The host →](host.md)
