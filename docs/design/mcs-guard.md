[↑ Summary](README.md) · [← The host](host.md) · [Diagram key](README.md#diagram-key)

# mcs-guard

`mcs-guard` protects the world on the host. It does one job per run, in its own short-lived container:

| Command | What it does |
|---|---|
| `mcs-guard backup` | backs up the world, trims the store, checks it, and writes the join message |
| `mcs-guard backup-terrain` | backs up the world's Distant Horizons terrain into a store of its own, keeping only the newest backup |
| `mcs-guard protect` | checks the world against the next release, then takes a protected backup |
| `mcs-guard undo` | restores a release's protected backup beside the world, then swaps the two |
| `mcs-guard status` | looks at the game, the world and the store, and writes `Status` |
| `mcs-guard record-copy` | updates the offsite copy's date in the join message |
| `mcs-guard restore <backup>` | restores a backup into a new folder beside the world |

All but `restore`, which is run by hand, are Doco-CD jobs. When each runs is on [the host's page](host.md#services), and so are the [settings](host.md#settings).

It exits non-zero when it refuses or fails, so Doco-CD reports the run as failed. `backup`, `backup-terrain`, `protect` and `undo` first take the world's `session.lock`, which the game holds while it runs, so none of them can run beside the game. The lock works across containers.

## Before a release

```mermaid
classDiagram
    class Protect {
        Maker: Maker
        NextRelease: string
        Next: GameVersion
        AcceptCutStop: bool
        Today: Time
    }
    class Maker {
        World: World
        Store: Store
        FreeDisk: func
        StoreID: string
        Folder: string
        Skip: string[]
        Release: string
        MinFreeDisk: int64
    }
    Protect --> Maker
```

- `Maker.Release` is the release the world was last played on. `NextRelease` is the one asked for.
- The world's version comes from `level.dat`, and versions are compared by their `DataVersion`. There is no world when its folder is missing, or holds nothing but datapacks and the lock.
- The last stop is `clean` when the line saying all dimensions are saved comes anywhere after the last stop began, and `cut` otherwise. It is empty when the game has never run.
- Minecraft 26.3 and newer don't write that line. There the stop is `clean` when `Thread RCON Listener stopped` comes after it began, with no line about a failed save. The game stops the RCON console only once its save step is over. With RCON off (`ENABLE_RCON` set to `false`), every stop on these versions counts as `cut`, and no backup is taken.
- A run's `For` is the release a protect was for.

`protect`:

1. With no release asked for, it refuses with `not-asked`.
2. It refuses with `no-store` or `wrong-store` when the store is missing or isn't the expected one, and with `running` when the game holds the lock.
3. A missing world is `done` with no backup before the server's first release, when `Release` is empty, whatever the last stop. After that release it refuses with `no-world`, whatever the last stop, and whether or not `AcceptCutStop` is set. If the run can't be recorded, as over the bare mount point of a disk that isn't mounted, `protect` still exits non-zero and says both. Over such a mount point `status` reports no world version and no `protect` run, which `mcsctl` goes by.
4. Then a version that can't be read refuses with `unknown`, whatever the last stop, and whether or not `AcceptCutStop` is set.
5. Then a stop that isn't clean refuses with `cut-short`, unless `AcceptCutStop` is set.
6. Then a world newer than `Next` refuses with `newer`. A cut stop that was accepted gets this check too, and then no backup.
7. Otherwise it takes a backup and protects it.

Every other release takes a protected backup. That includes one that only changes mods, because removing a mod can drop its blocks from the world.

Every backup of the world goes through `Maker`, which leaves out the paths in `Skip` and the join message's datapack, and refuses with `out-of-room` rather than leave less than `MinFreeDisk` free. An unchanged world adds nothing: the backup that holds it already is used, and keeps the release it has. A restic call that takes the store's lock waits up to 5 minutes for it; a call made with `--no-lock` never waits.

A **protected backup** is a snapshot with restic's `protected` tag, its release, and the day it was protected. Each release has at most one, its newest. Trims never remove one. Before each trim, `backup` takes the tag off all but the last `KeepReleases`, and off any protected for longer than `ProtectFor`, but never off the newest. A snapshot that loses the tag becomes an ordinary backup: `undo` can't use it, but it can be restored by hand while it lasts.

`LastRun` keeps the last result of each kind of run: `backup`, `protect` and `undo`.

| Outcome | Meaning |
|---|---|
| `done` | it finished |
| `refused` | it refused, and changed no backup and nothing in the world; a terrain backup may have freed unused room in its store first |
| `failed` | it went wrong part way |

| Failure | Meaning |
|---|---|
| `not-asked` | no release or undo is set for the job: the hold isn't applied yet |
| `no-store` | the store is missing |
| `wrong-store` | the store's ID isn't the expected one, or the store for the terrain holds backups of the world |
| `running` | the game still holds the world's lock |
| `cut-short` | the game's last stop didn't end in a clean save, and the owner hasn't accepted that |
| `unknown` | the world's version can't be read or isn't known |
| `no-world` | there is no world to protect, though the server has had a release |
| `no-terrain` | the world has no terrain files |
| `newer` | the world was saved by a newer Minecraft than the next release's |
| `nothing-to-undo` | the release to go back to has no protected backup in the store |
| `out-of-room` | the backup or the undo would leave less than `MinFreeDisk` free |
| `damaged` | a restic call found damage in the store |
| `undo-failed` | an undo couldn't finish; running it again does |
| `other` | anything else |

## Undo

An undo puts back the world as it was when an earlier release was last played, whether or not the Minecraft version changed. The hold commit gives the job that release and an ID for this undo.

```mermaid
classDiagram
    class Undo {
        World: World
        Store: Store
        StoreID: string
        FreeDisk: func
        MinFreeDisk: int64
        Swap: Swap
        ID: string
        To: string
        Last: Run
    }
```

The job:

1. Refuses with `not-asked` when no undo is asked for.
2. Is `done` again, changing nothing, when the last run had finished this same undo.
3. Finishes a swap that was cut off.
4. Checks the store and the lock. A cut stop doesn't matter here.
5. Chooses the newest protected backup of the release. It refuses with `nothing-to-undo` when there is none.
6. Throws away an unfinished copy from an earlier try, so that it doesn't count against the room, then refuses with `out-of-room` when the restored copy would not fit.
7. Restores into `<LEVEL>-for-<undo ID>`, a new folder beside the world.
8. Renames the world to `<LEVEL>-before-<undo ID>`, then renames the restored copy to take its place.

The current world stays whole and in place until the restore has finished, so a backup taken after an undo was cut short saves a good world. The set-aside world is never deleted.

## Backup routine

```mermaid
classDiagram
    class Routine {
        Maker: Maker
        Retention: Retention
        Today: Time
    }
    class Retention {
        Daily: int
        Weekly: int
        Monthly: int
        KeepReleases: int
        ProtectFor: Duration
    }
    Routine --> Retention
```

1. It checks the store, the lock and the last stop. After a stop that isn't clean it refuses with `cut-short`, and nothing is backed up or trimmed. When there is no world, it refuses with `cut-short` if the game never ran or its last stop was `cut`, and with `unknown` after a `clean` stop.
2. It backs up the world.
3. It trims the store by `Retention`, keeping the protected backups. Lowering a count deletes the extra backups at the next trim; the commit that lowered it is the approval.
4. It checks the store with `restic check`.

When step 3 or 4 fails and no damage is found, the run is `failed`, and its warning says that the world was saved all the same. The next good run makes up for what was left. One cause is a job that was killed, whose lock stays in the store. A lock is cleared once it is over 30 minutes old, and not before, since it can't be told from that of a restic that is still running. Until then a backup can be made beside a killed backup's lock, but the store can't be trimmed or checked.

Whatever the result, it then writes the [join message](#join-message).

## Terrain backup

`mcs-guard backup-terrain` backs up the terrain that Distant Horizons has built: every file in the world's folder, at any depth, whose name starts with `DistantHorizons.sqlite`, so the other dimensions' too. It goes into a store of its own, never the world's, and only the newest backup is kept there. `MCS_SKIP_PATHS` has no effect on it.

In order, it:

1. Refuses with `no-store` or `wrong-store` when its store is missing or isn't the expected one, with `running` when the game holds the lock, and with `cut-short` unless the last stop was clean.
2. Refuses with `wrong-store` when the store holds any backup without the `terrain` tag, so that it can never remove the world's backups.
3. Refuses with `unknown` when the world's version can't be read, as for a missing world. It refuses with `no-terrain` when there are no terrain files.
4. Clears what a killed run left in the store, though an unfinished pack file of it can stay, which is small beside the terrain. It then refuses with `out-of-room` rather than leave less than `MinFreeDisk` free.
5. Saves the files, tagged `terrain`, with the world's Minecraft version and release. Unchanged files make no new backup.
6. Checks the store.
7. Only then removes the earlier backup.

So the last backup goes only once the new one is saved and the store checked, and the store needs about twice the size of the files while both are there. The job records its run in [`runs`](#kept-on-disk), apart from `LastRun`, and fails if it can't. `Status` shows it under `Terrain`. It writes no [join message](#join-message), and says how it ended in its log.

## Restore

`mcs-guard restore <backup>` restores a snapshot into a new folder beside the world and changes nothing else, so it can run with the game up. It takes the start of a backup's ID, and names the folder `<LEVEL>-restored-<first 8 of the backup's ID>`. It refuses when that folder is already there, or when the copy would leave less than `MinFreeDisk` free. Swapping the folder in is done by hand during a hold, or by pointing `LEVEL` at it in a commit.

```mermaid
classDiagram
    class Restore {
        Store: Store
        StoreID: string
        FreeDisk: func
        MinFreeDisk: int64
        Beside: Beside
        Backup: string
    }
```

## Status

`mcs-guard status` changes nothing in the world or the store. It writes `Status` to the [exchange folder](host.md#the-exchange-folder), as a new file renamed into place, so `mcsctl` never reads half an answer. The place it writes to is a replaceable part.

```mermaid
classDiagram
    class Status {
        At: Time
        Game: GameState
        World: World
        Snapshots: Snapshot[]
        LastRun: map~RunKind, Run~
        FreeDisk: int64
        OffsiteCopy: Copied
        Terrain: Terrain
        Warnings: Warning[]
    }
    class World {
        Version: GameVersion
        LastStop: StopKind
    }
    class Snapshot {
        ID: string
        Time: Time
        Version: GameVersion
        Release: string
        Protected: bool
        ProtectedOn: Time
    }
    class Run {
        For: string
        At: Time
        Outcome: Outcome
        Failure: Failure
        Backup: string
    }
    class Copied {
        At: Time
        BackupAt: Time
    }
    class Terrain {
        LastRun: Run
        Copy: Copied
    }
    class Warning {
        ID: WarningID
        Text: string
    }
    Status --> World
    Status o-- Snapshot
    Status o-- Run
    Status --> Copied
    Status o-- Warning
    Status --> Terrain
    Terrain --> Run
    Terrain --> Copied
```

`Terrain` is there only when the server makes terrain backups, which `MCS_TERRAIN_STORE_ID` says ([settings](host.md#settings)). Its `Copy` is the newest offsite copy of the terrain that `mcs-guard` was told of.

The last stop is left out of `Status` while the game has its world open.

| GameState | Meaning |
|---|---|
| `down` | nothing holds the world's lock |
| `up` | the lock is held, and the game answers a server-list ping |
| `silent` | the lock is held, and the game doesn't answer: still starting, or stuck |

It only asks whether the lock is held (`F_GETLK`). Taking it, even for a moment, could stop the game from starting.

Warnings are worked out each time from the same facts, never stored:

| Warning | When |
|---|---|
| `backup-failed` | the last backup, protect or undo refused or failed; the text names the failure, and says so when the backup saved the world before it failed. `not-asked` and `running` from a protect or undo only mean it ran too early, and don't count |
| `store-missing` | the host's store is missing, has the wrong ID, or can't be read |
| `backup-old` | there is no backup, or the newest is too old |
| `copy-old` | there is no offsite copy, or the newest is too old |
| `terrain-failed` | the last terrain backup refused or failed; the text names the failure, and says so when the run saved the terrain before it failed. A `running` refusal counts too |
| `terrain-store-missing` | the terrain's store is missing, has the wrong ID, or can't be read |
| `terrain-old` | there is no terrain backup, or the last good run is longer ago than `MCS_WARN_IF_NO_TERRAIN_BACKUP_FOR`; a run that finds the terrain unchanged counts as a good one. It isn't raised beside `terrain-store-missing` |
| `terrain-copy-old` | the newest terrain backup has had no offsite copy for longer than `MCS_WARN_IF_NO_TERRAIN_COPY_FOR` since it was made |

## Join message

Players see one line when they join, such as `Last backup: Dec 22. Offsite copy: Dec 21.` It gives the date of the last backup that saved the world, the date of the newest offsite copy, and any warnings. This is the only notification there is. It gives dates, not ages, because an age goes stale while the game runs. What to do about a warning is for the owner, so `mcsctl status` says it and the join message doesn't.

It is the `mcs:join` function in a small datapack in the world, which the game runs whenever a player joins. It is checked on Minecraft 1.21.11 and 26.4.1. On 1.21.4 it shows no dates or warnings. Two jobs keep it current:

- `backup` writes the whole message while the game is stopped, and the game loads it at its next start. If the backup refused, or failed before the world was saved or because the store is damaged, the old date stays. The message says of each failure.
- `record-copy` updates the copy's date: in the datapack for the next start, and, if the game is `up`, in the running game through its console. The date sits in command storage, which is read each time, so nothing restarts or reloads. If the job can't run, the date catches up at the next backup. With no join message in the world yet, it leaves the date to the next backup.

The message can't show a problem that keeps the game down, or a missing backup store, since the backup job can't start without one. `mcsctl status` shows both.

The terrain's warnings are in the message too, from the next nightly backup: only `backup` writes them, so a new one, or one that has ended, shows from then. They come from the records and not the terrain's store, which the job doesn't read. So the message says that the terrain store is missing only when the last terrain backup refused because of it, and `terrain-store-missing` shows only in `mcsctl status`. The message's dates are always the world's.

## Kept on disk

`mcs-guard` keeps one small JSON file in `/data/mcs/`, with a format number: `runs`, which holds `LastRun` and the terrain's record: its last run, its last good run, and the backup that holds the terrain with when it was made. The terrain job records its runs there. `mcs-guard` is the file's only writer. Everything else is read fresh each run.

---

Next: [mcsctl →](mcsctl.md)
