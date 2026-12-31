# The whole system

The game runs on the stock `itzg/minecraft-server` image, which downloads Minecraft itself, so we publish none of Minecraft's files. Three small programs of ours look after its world, its versions and the players' own games. This page follows one release through them. To use them, read [Running your server](../guide/running-your-server.md).

- **`mcs-guard`** runs on the host, in short-lived containers. It backs up the world every night and before a release, backs up the faraway terrain of Distant Horizons now and then, checks that a release is safe for it, and puts the old world back on an undo.
- **`mcsctl`** runs on the owner's Mac. It makes releases, undoes them, copies backups offsite, and warns the owner before it acts.
- **[`mcplay`](launch.md)** runs on any Mac that plays: the owner's, and a Mac that only plays. It doesn't show the host's warnings first, and commits nothing.

Each part has a page:

1. **The whole system** (this page): how the parts fit, and the rules that protect the world.
2. **[The host](host.md)**: the services, the hold and the settings.
3. **[mcs-guard](mcs-guard.md)**: backups, the check before a release, undo and restore.
4. **[mcsctl](mcsctl.md)**: releases, undo, the offsite copy and warnings.
5. **[Launch](launch.md)**: how `mcplay` starts the game with the server's versions and a pack's mods, and joins the server.
6. **[Deployment](deployment.md)**: how a commit reaches the host.

## The server's side

```mermaid
flowchart LR
  subgraph owner[owner's Mac]
    C[mcsctl]
  end
  I[(infra repo: compose file)]
  subgraph host[host]
    D[Doco-CD]
    M[the game]
    G[mcs-guard jobs]
    W[(world)]
    S[(backup store)]
    T[(terrain store)]
  end
  K[(offsite store)]
  TK[(terrain offsite store)]
  C -- "commits holds and releases" --> I
  I -- "polled every minute or so" --> D
  C -- "asks for a job, over ssh" --> D
  D -- "starts and stops" --> M
  D -- "runs, on a schedule or when asked" --> G
  M -- "plays" --> W
  G -- "checks, puts back" --> W
  G -- "backs up" --> S
  G -- "backs up the terrain" --> T
  S -- "copied by mcsctl" --> K
  T -- "newest copied by mcsctl" --> TK
```

The infra repo is a private repo that says what runs on the host. Doco-CD, a container there, makes the host match it.

With Distant Horizons, the terrain it has built has a [store of its own](mcs-guard.md#terrain-backup), which keeps only the newest backup. `mcsctl` copies that one to [an offsite store of the terrain's own](mcsctl.md#the-terrains-offsite-copy).

`mcsctl` makes the offsite copy, so the host never needs the owner's cloud account.

## A release, step by step

A **release** is what the compose file [pins](host.md#the-release): the exact versions of Minecraft, Fabric, each mod and the image. Say the server runs Minecraft 1.21.11, and the owner runs `mcsctl release 26.4.1`. It works out the new pins, refuses a mod whose licence isn't allowed, and shows what changes. On a yes:

```mermaid
flowchart TD
  H["mcsctl commits a hold"] --> S["Doco-CD stops the game, and any players are warned first"]
  S --> P["the protect job checks the world and backs it up"]
  P -- "done" --> R["mcsctl commits the new pins and lifts the hold"]
  P -- "world missing or unreadable, whatever the job says: look first" --> T["the game stays held"]
  P -- "refused or failed for any other reason" --> B["mcsctl lifts the hold without the new pins"]
  P -- "nobody can say, or mcsctl was stopped" --> T
  R --> N["the game starts on 26.4.1 and converts the world"]
  B --> O["the game starts on 1.21.11 again"]
  T -- "the owner runs the same command again" --> H
```

A [hold](host.md#the-hold) is a commit that keeps the game stopped. It tells the job which release is coming. Its two commits, from a test repo and shortened:

```diff
mcsctl release 26.4.1: hold the game for 26.4.1-20261222-1645
-      replicas: 1
+      replicas: 0
-      MCS_NEXT_RELEASE: ""
+      MCS_NEXT_RELEASE: "26.4.1-20261222-1645"

mcsctl release 26.4.1: done, with the hold lifted
-  VERSION: "1.21.11"
+  VERSION: "26.4.1"
-      replicas: 0
+      replicas: 1
```

We wrote this part because the itzg image opens any world, without reading its version. A scheduled backup can't know that a release is coming, or put back a world and its release together.

## An undo

An undo takes the same path, with the `undo` job in place of `protect`. The job swaps folders:

```mermaid
flowchart LR
  subgraph during[while the backup is restored]
    W1["world: the current one, untouched"]
    C1["world-for-undo-…: the old one, filling up"]
  end
  subgraph after[after the swap]
    A2["world-before-undo-…: set aside, not deleted"]
    W2["world: the old one"]
  end
  W1 -- "renamed first" --> A2
  C1 -- "renamed second" --> W2
```

The restored world lacks everything played since that backup. If the job fails partway, the game stays held, because the world may have changed.

## The players' side

```mermaid
flowchart TD
  subgraph player["a Mac that plays, the owner's too"]
    F[(packs folder)]
    L[mcplay]
    PL[Prism Launcher]
    J[Minecraft]
  end
  M[the game]
  P[(Modrinth)]
  M -- "versions, when asked" --> L
  F -- "the pack's choice of mods" --> L
  P -- "files from Modrinth" --> L
  L -- "puts the files in, starts the game" --> PL
  PL -- "starts" --> J
  J -- "joins the server" --> M
```

A [pack](launch.md#packs-and-sets) is a named choice of mods, shaders and resource packs. `mcplay` asks the game at its address, as a player's game does. The answer gives the Minecraft version, and in the server's description those of Fabric and the mods, which `mcsctl` writes there.

## What the programs tell each other

`mcs-guard` and `mcsctl` pass two messages, as files in the [exchange folder](host.md#the-exchange-folder). `Status` says how the game, the world and the backups are. `Copied` gives the newest offsite copy. Each has a format number, so a program refuses a newer message instead of misreading it.

`mcsctl` and `mcplay` pass none. Before a release, `mcsctl` only reads the packs on the same Mac, to [warn of those](mcsctl.md#release) that aren't ready for the new version.

## Rules that protect the world

- None of our programs runs on the host when the game starts. A start, a reboot or a crash restart takes no backup and runs no check.
- A release or undo is committed only after its job succeeds and names that same release or undo. Otherwise the current release comes back, or the game stays held when starting it may not be safe. [Running a job](mcsctl.md#running-a-job) has every case.
- No release goes onto a world saved by a newer Minecraft, or one whose version can't be read. Minecraft itself would open a newer world and report healthy.
- A world is backed up only after a clean stop, so no backup is half saved. To get a fix to a game that keeps crashing, the owner can accept a stop that was cut short, and then no backup is taken.
- Every other release backs up the world first. Only the server's first may find no world; after it, a missing world keeps the game held. By default the last three releases' backups are protected for 30 days, and the newest for as long as it is the newest. No trim removes a protected one.
- Only a commit lifts a hold. A stop by hand isn't a hold: Doco-CD starts the game again at its next poll.
- A missing backup store, of the world or the terrain, on the host or offsite, is an error. Nothing creates a new one in its place.
- The last terrain backup, on the host and offsite, stays until the new one is complete: saved or copied there, and that store checked.
- An undo leaves the current world whole until the old one is fully restored, and then sets it aside.
- A bad value for one of our own settings stops each job or command that runs on it, and the message names the setting. Most settings of itzg and Doco-CD get only the [infra repo's check](deployment.md#checks).

## Where the code is

| Part | Code |
|---|---|
| Release and undo | `internal/mcsctl/release` plans, `hold` beside it decides what is committed, and `infra` commits |
| The host's jobs | `cmd/mcs-guard` and `internal/guard`: `backup`, `world`, `status` and `join` |
| Offsite copy | `internal/mcsctl/offsite` |
| Launch | `cmd/mcplay` and `internal/mcplay` |
| Messages | `internal/wire` |

## Diagram key

In class diagrams, `-->` holds (a field); `..>` builds or calls; `o--` contains. A box that says "see …" has more on that page.

---

Next: [The host →](host.md)
