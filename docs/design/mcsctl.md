# mcsctl

[↑ Summary](README.md) · [← mcs-guard](mcs-guard.md) · [Diagram key](README.md#diagram-key)

The owner looks after the server with `mcsctl`, from their Mac. A Mac that only plays, such as a player's, uses it for `launch` and `add-set`. It changes the host in only two ways: by committing to the infra repo, and by starting `mcs-guard` jobs.

Three things it must never do: commit a release with a mod outside the licence list, change the world without the owner's yes, or start a new offsite store in place of a missing one.

| Command | What it does |
|---|---|
| `mcsctl release <minecraft-version>` | pins a release, has a protected backup taken during a hold, and commits the release. `--accept-cut-stop` goes ahead after a stop that didn't save cleanly |
| `mcsctl undo [<release>]` | goes back one release, or to the named one |
| `mcsctl backup` | a backup by hand, through the `backup` job |
| `mcsctl status` | prints the host's report and its warnings; exits 1 if there is any warning, or the host or the infra repo gives no answer |
| `mcsctl watch` | run hourly by launchd: fetches the report and makes the offsite copy if it's due |
| `mcsctl launch [<pack>]` | asks the game what the server runs, brings the pack's instance in Prism Launcher in line with that and the pack's set, says what the set leaves out, starts the game through Prism Launcher and joins the server. With no pack named, it takes the one in the config. `--try <file>` starts the set in that file, in [a copy of the pack's instance](launch.md#trying-a-set-from-a-file) |
| `mcsctl add-set <pack> <file>` | adds a set's file to a pack on this Mac, for the Minecraft version written in it. A set the pack had for that version is replaced, and those for other versions stay. It needs no network and no config, and works on a Mac that only plays |
| `mcsctl config`, `mcsctl config set <key> <value>` | shows the config, or checks one value and then changes it. `config set play-only true` sets the Mac up only to play: only [what `launch` needs](#settings) has to be set, and the launchd job is taken away. `config set play-only false` doesn't set the job up: `mcsctl install` does |
| `mcsctl install` | writes the config, checking each value, and sets up the launchd job. Run again, it keeps the settings already there, fills the ones that aren't set and sets the job up anew. `--play-only`, when given, counts over the config. On a Mac set up only to play, only [what `launch` needs](#settings) has to be set, and it takes the job away instead of setting it up |

On a Mac set up only to play, `release`, `undo`, `backup`, `status` and `watch` refuse, saying so.

Its settings are one config file, and it refuses a bad value by the setting's name. Doco-CD's API key is a secret, kept apart from it.

## Settings

Each setting is a key in the config. `mcsctl install` takes each as a flag of the same name.

| Key | Default | What it is |
|---|---|---|
| `ssh-name` | none | the name ssh reaches the host by |
| `display-name` | the server | the name messages call the host by |
| `stack` | none | the name of the game's stack on the host, as in Doco-CD |
| `exchange-folder` | none | the folder on the host that `mcs-guard` leaves its report in |
| `api-port` | none | the port Doco-CD's API has on the host itself |
| `infra-clone` | none | the folder with this Mac's clone of the infra repo |
| `compose-file` | none | the game's compose file, as a path inside the clone |
| `allowed-licences` | none | the licences a mod may have, separated by commas |
| `offsite-store` | none | the location of the offsite store, as restic takes it; it is shown in full, so leave out any password |
| `offsite-store-id` | none | the ID the offsite store must have |
| `copy-interval` | 1d | the age of the newest offsite copy at which another is due, from 1h to 30d |
| `pack` | none | the pack that `mcsctl launch` starts when none is named; only `launch` needs it, so it may be left unset on the owner's Mac |
| `game-address` | none | the server's game address, as a player types it in Minecraft; only `launch` needs it, so it may be left unset on the owner's Mac |
| `game-memory` | none | the most memory the game may use: a whole number with G or M after it, such as 6G or 6144M, from 1G to 64G, where a G is 1024 M; only `launch` needs it, so it may be left unset |
| `play-only` | false | whether this Mac only plays, `true` or `false`. When `true`, the settings that have to be set are `pack` and `game-address` |

A Mac set up only to play has to have `pack` and `game-address`, and may leave the rest unset. The owner's Mac may leave `pack` and `game-address` unset.

Setting `play-only` back to `false` doesn't bring the hourly job back: `mcsctl install` does, once the owner's settings are there. An edit of the config file by hand leaves the job as it is until `mcsctl install` is run.

## The host

```mermaid
classDiagram
    class Host {
        +SSHName: string
        +Stack: string
        +ExchangeFolder: string
        +APIPort: string
        +APIKey: string
    }
    class Report {
        +Held: bool
        +HeldErr: error
        +Job: string
        +Guard: Status
        +New: bool
        +Err: error
    }
    class Status {
        see mcs-guard
    }
    Host ..> Report : answers
    Report --> Status
```

`Host` is the way to the host, over ssh. Messages call the host only by its display name, "the server" unless the config says otherwise.

A `Report` joins three things: whether the game is held, from the infra repo (the game's `replicas` is `0`); the job now running, from Doco-CD's job list; and `mcs-guard`'s `Status`, from the `status` job. `mcsctl` reads the job list first. If another job is running, the report names it and shows the last saved `Status` with its time. Otherwise it runs the `status` job and reads the `Status` from the exchange folder. When the host can't be reached, the report shows the last saved `Status`. A `status` job that gives the last `Status` again is an error too.

**Only `Host` talks to Doco-CD.** Its API, job names and job list, and the exchange folder's files, all stay behind `Host`. How often Doco-CD polls, and when a job is tried again, belong to the package `internal/mcsctl/hold`. The offsite copy reads the host's store over ssh through `internal/mcsctl/restic`, not through `Host`.

The rest of `mcsctl` asks `Host` for only three things, and in tests a fake `Host` stands in for the server:

- fetch what the host says for a `Report`
- run a backup, a protect or an undo, and give back its `LastRun`
- record an offsite copy

This layer is kept tight: it decides nothing about releases, undos or warnings, and an operation is added only when a command needs it.

## Running a job

`mcsctl` runs `backup`, `protect` and `undo` the same way:

1. Starts the job through Doco-CD's API.
2. Asks Doco-CD how that run is, every 10 seconds, until it's over, then reads `LastRun`. After 30 failed asks in a row it takes the result as unknown.

`backup` runs its job once. For `protect` and `undo`, which run during a hold, there are two more steps:

3. Waits a minute and tries again, when it was only too early or the result isn't known:
   - The job refused because the hold isn't in force yet (`not-asked`) or the game is still running (`running`), or it ran for an earlier attempt. `mcsctl` gives up after 30 minutes, which is longer than the game's whole stop.
   - Nobody can say how the run went. `mcsctl` gives up after three tries in a row.
4. Goes on only when the run succeeded and `LastRun.For` is this release or undo.

**When it can't go on,** `mcsctl` says why and commits the hold's lifting, so the current release comes back. The game stays held only when:

- an `undo` failed partway, left no record of how it went, didn't start again after it may have run, or is recorded as done but Doco-CD says its job failed
- `mcsctl` was stopped, or lost contact with the host three tries in a row, before it knew the result
- an earlier undo already changed the world, and this attempt can't go on
- an `undo` was done but its pins couldn't be committed
- a `protect` was done but the release's commit was left in the clone and couldn't be taken back
- lifting the hold itself failed
- a later run of an unfinished command ends before its job, because its hold commit fails, the owner says no, or the release or undo can't be worked out any more, as when a mod no longer has a stable version

Running the same command again finishes it, once what the message names is put right. If the release can't be worked out any more, the owner lifts the hold by hand, as [the runbook on a stuck hold](../runbooks/stuck-hold.md) shows. The messages are explained in [troubleshooting](../runbooks/troubleshooting.md).

Before the hold, `mcsctl` waits up to 15 minutes for a starting game, and goes ahead if it still isn't up. After the last commit it waits up to 40 minutes for the game to be `Up`, and says so if it isn't known to be.

Each commit goes through the infra repo's `make check` first, and the clone must have no uncommitted edit of the compose file.

## Release

```mermaid
classDiagram
    class Repo {
        +Runner: Runner
        +Clone: string
        +ComposeFile: string
    }
    class Release {
        +ID: string
        +Minecraft: GameVersion
        +Image: Image
        +FabricLoader: string
        +FabricLauncher: string
        +Mods: []ModPin
    }
    class Image {
        +Tag: string
        +Digest: string
    }
    class ModPin {
        +Project: string
        +Version: string
        +Number: string
        +Licence: string
    }
    class GameVersion {
        see mcs-guard
    }
    Repo ..> Release : reads and commits
    Release --> GameVersion
    Release --> Image
    Release o-- ModPin
```

`mcsctl release <minecraft-version>`:

1. Reads the version from Mojang: the Java version, and the `DataVersion` from the server file's own version record. The server file is never kept.
2. Picks the newest `itzg/minecraft-server` image for that Java, by digest, and the newest stable Fabric loader and launcher.
3. Picks the newest stable Modrinth version of each current mod for that Minecraft version and Fabric, adds the mods they require, and records each licence. itzg downloads exactly the file picked and checks its hash.
4. Refuses if any mod has no stable version, or a licence outside `allowed-licences`, naming each one.
5. Shows how the pins of the `minecraft` service change, warns by name of each pack on this Mac that has no set for the new Minecraft version, and asks for a yes. A pack without a set doesn't stop the release, and while the game is held the warning doesn't advise a no. When the Mac's packs can't be read, it warns of that and still asks.
6. Commits and pushes a [hold](host.md#the-hold) naming the new release. Each run makes a new release ID.
7. Runs the `protect` job (see [Running a job](#running-a-job)).
8. Commits and pushes the new pins, and the [versions line](host.md#the-release) of the server's description, with the hold lifted, in one commit, and waits until the game is `Up`.

After a cut-short stop, `protect` refuses and the old release comes back. If the game then runs well, its next stop is clean, and running the release again works. A game that keeps crashing never stops cleanly, so `--accept-cut-stop` is how a fix reaches it. That release takes no backup. `mcsctl` says so when it asks the owner's yes, and names the backup an undo would use.

## Undo

`mcsctl undo` goes back one release, or to the release the owner names:

1. Picks the backup: the newest protected one from a release other than the current one, or the named release's. Without a name it skips releases an earlier undo went back past. It stops if there is no such backup, if the named release is the current one, or if the release's pins aren't in the infra repo's history.
2. Shows the release and the backup's time, names the releases in between that have no protected backup, and asks the owner to confirm losing what was played since.
3. Commits and pushes a [hold](host.md#the-hold) naming the release and a new undo ID.
4. Runs the `undo` job.
5. Commits and pushes that release's pins, ID included, and its [versions line](host.md#the-release), with the hold lifted, in one commit, and waits until the game is `Up`.

After an undo was left held, `mcsctl undo` finishes it with the same ID and release, even when only the last commit was missing, and doesn't ask again. It refuses to change the release partway.

If the host was lost, the protected backups are also in the offsite store. Restoring one to a new host is done by hand with `restic restore`.

## Launch

`mcsctl launch` asks the game what the server runs, puts a pack's mods, shaders and resource packs in an instance of Prism Launcher at those versions, starts the game and joins the server. It needs nothing of the host but the game itself, and it reads no infra repo. [Launch](launch.md) says how, with the sets and how to try one.

## Offsite copy

```mermaid
classDiagram
    class Copier {
        +Stores: Stores
        +From: HostStore
        +OffsiteID: string
    }
    class Stores {
        +Host: Store
        +Offsite: Offsite
        +FreeDisk: func
    }
    class HostStore {
        +Folder: string
        +ID: string
        +Keep: Retention
    }
    class Retention {
        +Daily: int
        +Weekly: int
        +Monthly: int
    }
    Copier --> Stores
    Copier --> HostStore
    HostStore --> Retention
```

A Mac set up only to play has no hourly job, so it makes no offsite copies.

The host's store is read over ssh. Its folder, ID and daily, weekly and monthly counts come from the `backup` job in the infra repo's compose file. The offsite store is any location restic accepts, such as a folder synced to a cloud drive. **Its location and expected ID are set in `mcsctl`'s config, as `offsite-store` and `offsite-store-id`. A missing store, or one with another ID, is an error; `mcsctl` never makes a new one in its place.**

A copy is due when the newest backup in the offsite store is older than `copy-interval`, or there is none. Then `watch`:

1. Copies every backup the offsite store lacks, tags included, so protected backups always arrive.
2. Sets the `protected` tags there to match the host's, trims the store with the same counts as the host's, and checks it.
3. Writes the record of the copy to the exchange folder and runs the `record-copy` job, so players see the new date at once. The copy counts even if the job can't run; players then see the date after the next backup.

A copy that meets a store in use waits for the next run. So does one that needs more room than a local offsite folder has free. The newest copy's time is read from the offsite store, not saved.

## Before acting

Every command except `config`, `install` and `add-set`, which never reach the host, and `launch`, which needs nothing of it but the game, first fetches the `Report` and prints its warnings. A command that would make things worse refuses instead, saying why and what to do. `status` doesn't refuse: when the host can't be reached it prints the last report.

| Command | Refuses when |
|---|---|
| `release`, `undo`, `backup`, `watch` | the host can't be reached |
| `release`, `undo`, `backup` | the game is held by an unfinished release or undo (the hold's commit names the command, and only that command again goes ahead), or the infra repo can't say whether it is |
| `undo` | its own checks fail (see [Undo](#undo)) |

A game held by hand, with no unfinished command, doesn't make them refuse.

`mcsctl` adds three warnings of its own to those in `Status`:

| `Warning` | Raised when |
|---|---|
| `game-down` | the game is down, not held, and no job is running; the text says when the last stop was cut short, as after a crash |
| `unhealthy` | the game gives no answer: still starting, or stuck |
| `held` | the game is held and no job is running: a release or undo didn't finish |

## Kept on disk

All are in `~/Library/Application Support/mcsctl`.

| File | Holds | Writer |
|---|---|---|
| `config.json` | the [settings](#settings) | `mcsctl install`, `mcsctl config set` |
| `packs/<pack>/<minecraft-version>.json` | a [set of a pack](launch.md#packs-and-sets) | `mcsctl add-set` |
| `records/last-report.json` | the last report from the host | every command that fetches the `Report` |
| `doco-cd-api-key` | Doco-CD's API key | the owner; `mcsctl` never writes it |
| `watch.log` | what `watch` printed | launchd; each run of `watch` cuts it down to its newest 0.5 MB, so that it stays under 1 MB |

`launch` also keeps its record, `mcsctl.json`, in each [instance it makes](launch.md#what-it-may-change).

---

Next: [Launch →](launch.md)
