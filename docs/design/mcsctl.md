# mcsctl

[↑ Summary](README.md) · [← mcs-guard](mcs-guard.md) · [Diagram key](README.md#diagram-key)

The owner looks after the server with `mcsctl`, from their Mac. Playing is done with `mcplay`, not with `mcsctl`: see [Launch](launch.md). It changes the host in only two ways: by committing to the infra repo, and by starting `mcs-guard` jobs.

It needs a Mac, ssh to the host, this Mac's clone of the infra repo with leave to push, and Doco-CD's API key, and it runs `ssh`, `git`, `make`, `restic` and `launchctl`. From the internet it reads a release's versions from Mojang, Docker Hub, Fabric and Modrinth, and gets its own updates from GitHub. [Set up a Mac](../runbooks/setup-mac.md) shows how to get a Mac ready.

Three things it must never do: commit a release with a mod outside the licence list, change the world without the owner's yes, or start a new offsite store in place of a missing one.

| Command | What it does |
|---|---|
| `mcsctl release <minecraft-version>` | pins a release, has a protected backup taken during a hold, and commits the release. `--accept-cut-stop` goes ahead after a stop that didn't save cleanly |
| `mcsctl undo [<release>]` | goes back one release, or to the named one |
| `mcsctl backup` | a backup by hand, through the `backup` job |
| `mcsctl status` | says when `mcsctl` updated itself to the version in use, and prints the host's report and its warnings; exits 1 if there is any warning, or the host or the infra repo gives no answer |
| `mcsctl watch` | run hourly by launchd: [updates `mcsctl`](#updating), fetches the report, makes the [offsite copy](#offsite-copy) of the world's backups if it's due, and [copies the newest terrain backup](#the-terrains-offsite-copy) if it isn't offsite yet |
| `mcsctl config`, `mcsctl config set <key> <value>` | shows the config, or checks one value and then changes it |
| `mcsctl install` | writes the config, checking each value, and sets up the launchd job. Run again, it keeps the settings already there, fills the ones that aren't set and sets the job up anew |
| `mcsctl update` | brings `mcsctl` to the newest version: [updating](#updating) |

`mcsctl --version` prints the version, and `mcsctl --help` lists the commands. `--help` after a command shows that command's arguments and flags.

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
| `offsite-store` | none | the location of the offsite store of the world's backups, as restic takes it; it is shown in full, so leave out any password |
| `offsite-store-id` | none | the ID that offsite store must have |
| `terrain-offsite-store` | none | the location of the [terrain's offsite store](#the-terrains-offsite-copy), the terrain's own and not the world's, as restic takes it; needed only when the server backs up its terrain; it is shown in full, so leave out any password |
| `terrain-offsite-store-id` | none | the ID the terrain's offsite store must have; needed only when the server backs up its terrain |
| `copy-interval` | 1d | the age of the newest offsite copy of the world's backups at which another is due, from 1h to 30d |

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
        +TerrainCopy: FailedCopy
    }
    class Status {
        see mcs-guard
    }
    Host ..> Report : answers
    Report --> Status
```

`Host` is the way to the host, over ssh. Messages call the host only by its display name, "the server" unless the config says otherwise.

A `Report` joins four things: whether the game is held, from the infra repo (the game's `replicas` is `0`); the job now running, from Doco-CD's job list; `mcs-guard`'s `Status`, from the `status` job; and this Mac's last try at the [terrain's offsite copy](#the-terrains-offsite-copy), when that failed, from a file that `watch` keeps on this Mac. The failed try is what raises [`terrain-copy-failed`](#before-acting). `mcsctl` reads the job list first. If another job is running, the report names it and shows the last saved `Status` with its time. Otherwise it runs the `status` job and reads the `Status` from the exchange folder. When the host can't be reached, the report shows the last saved `Status`. A `status` job that gives the last `Status` again is an error too.

**Only `Host` talks to Doco-CD.** Its API, job names and job list, and the exchange folder's files, all stay behind `Host`. How often Doco-CD polls, and when a job is tried again, belong to the package `internal/mcsctl/hold`. The offsite copies read the host's stores over ssh through `internal/mcsctl/restic`, not through `Host`.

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

**When it can't go on,** `mcsctl` says why and commits the hold's lifting, so the current release comes back. When the mods in `MODRINTH_PROJECTS` were edited since that release was made, `release` and `undo` put its mods back in the same commit, since the edit went up with the hold, and say to make the edit again. The other pins stay as they are. The game stays held only when:

- an `undo` failed partway, left no record of how it went, didn't start again after it may have run, or is recorded as done but Doco-CD says its job failed
- a `protect` refused because there is no world (`no-world`) or because it can't tell which Minecraft saved it (`unknown`), also when that was an earlier attempt's and the hold isn't applied in time, or the job then doesn't start or leaves no record. The message then says to put a missing world back before the game starts, and to look at an unreadable one first
- a `protect` left no record, or refused or failed for any other reason, and the report made after it has no world version. The job looks for the backup store before the world, so when both are on a disk that isn't mounted it refuses over the store alone. The same holds when the job doesn't start and the report from before the release has no world version. So running a release again while the world is still missing never lifts the hold. The message then says to put the world back, or look at it, first. The server's first release is the exception, since it may have no world: there only a missing record counts
- `mcsctl` was stopped, or lost contact with the host three tries in a row, before it knew the result
- an earlier undo already changed the world, and this attempt can't go on
- an `undo` was done but its pins couldn't be committed
- a `protect` was done but the release's commit was left in the clone and couldn't be taken back
- lifting the hold itself failed
- a later run of an unfinished command ends before its job, because its hold commit fails, the owner says no, or the release or undo can't be worked out any more, as when a mod no longer has a stable version

Running the same command again finishes it, once what the message names is put right. If the release can't be worked out any more, the owner lifts the hold by hand, as [the runbook on a stuck hold](../runbooks/stuck-hold.md) shows. Where a message needs more than it can hold, it names the runbook that has the rest.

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
5. Shows how the pins of the `minecraft` service change, warns by name of each of `mcplay`'s packs on this Mac that has no set for the new Minecraft version ([packs and sets](launch.md#packs-and-sets)), and asks for a yes. When there is no such pack, it says nothing of packs. A pack without a set doesn't stop the release, and while the game is held the warning doesn't advise a no. When those packs can't be read, it warns of that and still asks.
6. Commits and pushes a [hold](host.md#the-hold) naming the new release. Each run makes a new release ID.
7. Runs the `protect` job (see [Running a job](#running-a-job)).
8. Commits and pushes the new pins, and the [versions line](host.md#the-release) of the server's description, with the hold lifted, in one commit, and waits until the game is `Up`.

After a cut-short stop over a world that can be read, `protect` refuses and the old release comes back. If the game then runs well, its next stop is clean, and running the release again works. A game that keeps crashing never stops cleanly, so `--accept-cut-stop` is how a fix reaches it. That release takes no backup. `mcsctl` says so when it asks the owner's yes, and names the backup an undo would use.

## Undo

`mcsctl undo` goes back one release, or to the release the owner names:

1. Picks the backup: the newest protected one from a release other than the current one, or the named release's. Without a name it skips releases an earlier undo went back past. It stops if there is no such backup, if the named release is the current one, or if the release's pins aren't in the infra repo's history.
2. Shows the release and the backup's time, names the releases in between that have no protected backup, and asks the owner to confirm losing what was played since.
3. Commits and pushes a [hold](host.md#the-hold) naming the release and a new undo ID.
4. Runs the `undo` job.
5. Commits and pushes that release's pins, ID included, and its [versions line](host.md#the-release), with the hold lifted, in one commit, and waits until the game is `Up`.

After an undo was left held, `mcsctl undo` finishes it with the same ID and release, even when only the last commit was missing, and doesn't ask again. It refuses to change the release partway.

If the host was lost, the protected backups are also in the offsite store. Restoring one to a new host is done by hand with `restic restore`.

## Offsite copy

The world's backups and the newest [terrain backup](mcs-guard.md#terrain-backup) each have an offsite store of their own. What follows is about the world's, up to [the terrain's offsite copy](#the-terrains-offsite-copy).

```mermaid
classDiagram
    class Copier {
        +Stores: Stores
        +From: HostStore
        +OffsiteID: string
        +LastTrim: Time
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
        +KeepReleases: int
        +ProtectFor: Duration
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

The host's store is read over ssh. Its folder, ID, daily, weekly and monthly counts, `MCS_KEEP_RELEASES` and `MCS_PROTECT_FOR` come from the `backup` job in the infra repo's compose file. The offsite store is any location restic accepts, such as a folder synced to a cloud drive. **Its location and expected ID are set in `mcsctl`'s config, as `offsite-store` and `offsite-store-id`. A missing store, or one with another ID, is an error; `mcsctl` never makes a new one in its place.**

A copy is due when the newest backup in the offsite store is older than `copy-interval`, or there is none. Then `watch`:

1. Copies every backup the offsite store lacks, tags included, so protected backups always arrive.
2. Sets the `protected` tags there to match the host's, trims the store with the same counts as the host's, and checks it. When the host's store has [lost backups](../runbooks/backup-store.md#the-hosts-store-has-lost-backups), it takes no tag off and trims nothing: it only gives the host's tags to backups that have none, and checks the store.
3. Writes the record of the copy to the exchange folder and runs the `record-copy` job, so players see the new date at once. The copy counts even if the job can't run; players then see the date after the next backup.

A backup that was in the offsite store and is gone from the host's is lost when restic's own dry run of the counts, over all known backups, still keeps it. A protected one is also lost when the host's [rule for ending protection](mcs-guard.md#before-a-release), as of its last trim, wouldn't have ended its protection. The time of a protection is judged as of the last backup job that ended well, and none has run out when the last job didn't end well or isn't known.

A copy that meets a store in use waits for the next run. So does one that needs more room than a local offsite folder has free. The newest copy's time is read from the offsite store, not saved.

### The terrain's offsite copy

When the infra repo's compose file has a `backup-terrain` job, `watch` also keeps the newest terrain backup offsite. The host's terrain store is the folder that the job mounts, and its `MCS_STORE_ID` is the ID it must have. The offsite one is set as `terrain-offsite-store` and `terrain-offsite-store-id`. Without the job, `watch` does and says nothing about the terrain, and needs neither setting.

A copy is made when the terrain's offsite store has neither the host's newest terrain backup nor a newer one. Every run looks, whatever `copy-interval` says. Then `watch`:

1. Copies that backup, and no older one.
2. Sees that the offsite store lists it, and checks the store.
3. Leaves on the host, in the [exchange folder](host.md#the-exchange-folder), when the copy was made and when its backup was, so that `Status` can say whether the copy is overdue.
4. Only then removes every older backup there.

So the older backup goes only once the new one is there and the store is checked. A run also removes what an earlier one was cut off before removing. One with nothing to copy and one backup there frees what no backup in the store uses, so a removal cut off at any point is finished by the next run. When the host's store has no terrain backup, the offsite store is left as it is.

Step 3 is taken only when the server makes terrain backups and doesn't have that backup's date yet, so a run with nothing to copy does it too. If the host can't be told, the copy still counts: `watch` says so, and the next run tries again. A run with nothing to copy checks the offsite store after a failed try, and before it leaves a date on the server, since the check after the copy may have had to wait. So no date is left without a check in the same run.

It refuses, copies and removes nothing, and says why, when:

- a setting is missing
- `terrain-offsite-store-id` is the same as `offsite-store-id`, since the terrain needs a store of its own
- the host's terrain store or the offsite one is missing, or has another ID. It never makes a new one in its place
- either store holds a backup that isn't a terrain backup

A store in use at any step, the check and the removal included, waits for the next run, and so does a copy that needs more room than a local offsite folder has free, after `watch` has freed what no backup there uses. Neither is a failure.

Neither copy holds up the other: a failure of the world's still lets the terrain's run, and `watch` reports each.

## Before acting

Every command except `config`, `install` and `update`, which never reach the host, first fetches the `Report` and prints its warnings. A command that would make things worse refuses instead, saying why and what to do. `status` doesn't refuse: when the host can't be reached it prints the last report. `watch` [updates `mcsctl`](#updating) before it fetches the `Report`, so it does that also when the host can't be reached or a setting is bad.

| Command | Refuses when |
|---|---|
| `release`, `undo`, `backup`, `watch` | the host can't be reached |
| `release`, `undo`, `backup` | the game is held by an unfinished release or undo (the hold's commit names the command, and only that command again goes ahead), or the infra repo can't say whether it is |
| `undo` | its own checks fail (see [Undo](#undo)) |

A game held by hand, with no unfinished command, doesn't make them refuse.

Under each warning, `mcsctl` says what to do about it. It leaves out the warning of a release's failed `protect` once the game isn't held and a later `backup` job was done, since the current release is then back and its backups work. It adds four of its own to those in `Status`:

| `Warning` | Raised when |
|---|---|
| `game-down` | the game is down, not held, and no job is running; the text says when the last stop was cut short, as after a crash |
| `unhealthy` | the game gives no answer: still starting, or stuck |
| `held` | the game is held and no job is running: a release or undo didn't finish |
| `terrain-copy-failed` | the last try on this Mac at the [terrain's offsite copy](#the-terrains-offsite-copy) failed; the text is what that try said |

`terrain-copy-failed` ends when a later try on this Mac goes well, when the compose file has no `backup-terrain` job any more, or when `Status` shows a copy made since the failure, as by another Mac. It isn't shown when the server makes no terrain backups, or its `mcs-guard` is too old to say. A copy that only waits is no failure: it raises nothing and leaves an earlier warning as it is.

No advice for a terrain warning names `mcsctl backup`, which backs up only the world.

## Updating

`mcsctl update` brings this copy to the newest release of `mc-managed`, which it gets from the project's releases on GitHub. It says which version it went from and to, or that it is already the newest. The download is checked against the release's checksums before it is put in place, and an update that fails leaves the program as it was. It needs no settings.

`mcsctl` updates only itself, so `mcplay` is updated with its own command, and [as it starts a game](launch.md#updating). A copy built from the code by hand isn't updated: `mcsctl update` prints the line that installs the released one.

The hourly job, `mcsctl watch`, does the same before its other work, so that a fault in a version can't keep its own fix away. It says that it updated in `watch.log`, and `mcsctl status` says so too for as long as that version is the one in use. This is no warning. An update that fails is a warning in the log: the job does its other work, and tries again at its next run. A copy built by hand is left alone, without a word in the log. No other command looks for a new version.

The program's file is replaced whole, so a release or undo that is running finishes on the version it started with, and so does the run of `watch` that updated.

## Kept on disk

All are in `~/Library/Application Support/mcsctl`.

| File | Holds | Writer |
|---|---|---|
| `config.json` | the [settings](#settings) | `mcsctl install`, `mcsctl config set` |
| `records/last-report.json` | the last report from the host | every command that fetches the `Report` |
| `doco-cd-api-key` | Doco-CD's API key | the owner; `mcsctl` never writes it |
| `records/last-update.json` | the versions the last update by `watch` went from and to, and when | `watch` |
| `records/terrain-copy.json` | when the last try at the terrain's offsite copy failed, and why; there is none after a try that went well | `watch` |
| `watch.log` | what `watch` printed | launchd; each run of `watch` cuts it down to its newest 0.5 MB, so that it stays under 1 MB |

---

Next: [Launch →](launch.md)
