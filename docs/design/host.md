[↑ Summary](README.md) · [Diagram key](README.md#diagram-key)

# The host

On the host, one compose project from the infra repo runs the game and the jobs that look after it. The jobs run `mcs-guard`, the only code of ours here. The rest is configuration: which images run, which jobs Doco-CD may start, and with which settings. Doco-CD keeps the host in step with the repo (see [Deployment](deployment.md)).

## Services

```mermaid
flowchart LR
  doco["Doco-CD"]
  game["minecraft<br/>the game"]
  backup["backup job<br/>nightly"]
  protect["protect job<br/>on request, at a release"]
  undo["undo job<br/>on request, at an undo"]
  terrain["backup-terrain job<br/>monthly"]
  ask["status and record-copy jobs<br/>on request"]
  exchange[("exchange folder")]
  data[("world folder")]
  store[("backup store")]
  tstore[("terrain store")]
  doco -- "deploys, holds, restarts" --> game
  doco -- "runs" --> backup
  doco -- "runs" --> protect
  doco -- "runs" --> undo
  doco -- "runs" --> terrain
  game -- "plays" --> data
  backup -- "backs up, trims, checks" --> store
  backup -. "keeps it stopped while it runs" .-> game
  protect -- "reads, checks" --> data
  protect -- "protected backup" --> store
  undo -- "restores beside, swaps" --> data
  undo -- "reads" --> store
  terrain -- "reads" --> data
  terrain -- "backs up, checks" --> tstore
  terrain -. "keeps it stopped while it runs" .-> game
  doco -- "runs" --> ask
  ask -- "Status out, Copied in" --> exchange
  backup -- "reads Copied" --> exchange
  ask -- "pings, sets the copy's date" --> game
  ask -- "reads" --> store
```

| Service | Runs |
|---|---|
| `minecraft` | always (`restart: unless-stopped`), unless held |
| `backup` | on its schedule, nightly by default, or when `mcsctl` asks. It stops the game first (`stop_services: minecraft`), and starts it again whatever the result, unless it is held |
| `backup-terrain` | on its schedule, monthly in the sample, or when the owner [starts it by hand](../runbooks/setup-server.md#start-the-terrain-backup-by-hand). It stops the game first, and starts it again as `backup` does |
| `protect` | when `mcsctl` asks, during a hold |
| `undo` | when `mcsctl` asks, during a hold |
| `status` | when `mcsctl` asks, held or not |
| `record-copy` | when `mcsctl` asks, after an offsite copy |

`minecraft` runs the `itzg/minecraft-server` image, and each job runs the [`mcs-guard`](mcs-guard.md) command it is named after, from the `mcs-guard` image. `mcs-guard` has a seventh command, `restore`, with no service of its own: the owner runs it by hand (see [Restore](../runbooks/restore.md)).

Each image is named by digest, its content hash (`image: name:tag@sha256:…`). A tag can be moved to a new build and a digest can't, so the host runs exactly what was committed.

The six jobs are Doco-CD one-shot jobs (`cd.doco.job.enabled`, `execution_mode: one_off`). Doco-CD wants a schedule on every job, so all but `backup` and `backup-terrain` carry one that never comes round (`@every 87600h`). `mcsctl` starts all but `backup-terrain` through Doco-CD's API: `POST /v1/api/job/<stack>-<service>-1/run`. With `?wait=true` the request stays open until the job ends, and the answer says only whether it succeeded: `mcsctl` runs `status` and `record-copy` this way. It starts `backup`, `protect` and `undo` with `?wait=false`, then asks how the run is until it ends. The API needs a key with the write role, and listens on the host's loopback only, so `mcsctl` reaches it over ssh.

While a job runs, Doco-CD locks the stack, so no deploy lands mid-job, and a second job waits its turn. A poll that meets the lock is skipped, so a job can delay a deploy by a poll, but doesn't block it.

The game and all six jobs mount the world folder at `/data`. `backup`, `protect` and `undo` also mount the backup store at `/backups`, with `create_host_path: false`, so a missing store fails the job. `backup-terrain` mounts the terrain's store there in the same way, from a folder of its own, `terrain-backups` in the sample. `status` mounts the folder above the store instead, at `/host`, read-only, so it can still run and report a missing store. It looks for the store in `/host/backups`, so the store's folder is called `backups`. It looks for the terrain's store in `/host/terrain-backups`, so that one's folder has to be called `terrain-backups` and be beside `backups`. The jobs reach the game by its service name, `minecraft`: its game port, 25565, and its console, 25575.

## The exchange folder

`mcs-guard` and `mcsctl` pass each other small files through one folder on the host, made at setup. `backup`, `status` and `record-copy` mount it at `/exchange`, and `mcsctl` reads and writes it over ssh. That way `mcsctl`'s login needs no access to Docker.

| File | Holds | Writer |
|---|---|---|
| `status` | the last `Status` | the `status` job |
| `copied` | `Copied`: the newest offsite copy | `mcsctl` |
| `terrain-copied` | `Copied`: the newest offsite copy of the terrain | `mcsctl` |

## The hold

A hold is the `minecraft` service's `deploy.replicas` set to `0` in a commit. Doco-CD stops the game at its next poll, gracefully, and removes the container; the world's volume stays. It keeps the game stopped through later polls, its own restarts, its jobs and a reboot of the host. A commit that sets `replicas` back to `1` lifts the hold.

`mcsctl` edits the compose file in place, so the lines it changes have to be written out in their own service, not shared through an anchor. These are `replicas`, in `minecraft`'s `deploy` section, and the values a hold sets for a job, in that job's `environment`. They are `""` when nothing is asked of the job.

`mcsctl` makes every hold, as the first commit of a release or an undo. A game that is still starting can miss the stop and be killed later, so `mcsctl` first waits until the game is `Up`. After 15 minutes it goes ahead anyway, so a fix still reaches a crashing game. It doesn't wait when the game is already held. The hold commit also tells the job what to do, in the job's own [settings](#settings). The commit after the job clears them and lifts the hold, with the new release or the current one (see [Running a job](mcsctl.md#running-a-job)).

A stop by hand isn't a hold. Doco-CD's drift check starts the game again at its next poll.

## The release

The release is the `minecraft` service's pins. `mcsctl release` and `mcsctl undo` write them, and nothing else does. The two fixed values, `TYPE=FABRIC` and `MODRINTH_DOWNLOAD_DEPENDENCIES=none`, are written by the owner; `mcsctl` refuses to pin without them.

| Setting | Pins |
|---|---|
| image digest | itzg's build, and with it the Java version (`java21`, `java25`…) |
| `VERSION` | the Minecraft version |
| `FABRIC_LOADER_VERSION`, `FABRIC_LAUNCHER_VERSION` | the Fabric loader, with `TYPE=FABRIC` |
| `MODRINTH_PROJECTS` | each mod as `project:versionID`, with `MODRINTH_DOWNLOAD_DEPENDENCIES=none`, since the release lists every dependency itself |
| `MCS_DATA_VERSION` | the world format this Minecraft version writes |
| `MCS_RELEASE` | the release's ID: its Minecraft version and when it was made, such as `1.21.4-20261222-1530`. An undo puts the old ID back with the old pins |

In the same commit as the pins, they write the second line of the server's description, `MOTD`, as `mcs1:<fabric-version>:<version-id>.<version-id>`: the Fabric loader, and the ID of the Modrinth version of each pinned mod. [`mcplay`](launch.md#where-the-versions-come-from) reads it from the game's answer. The first line is the owner's: neither command changes it, and an undo keeps the one there now, not the older release's. A second line written by hand is replaced, and anything below it goes. The description isn't a pin, so a missing `MOTD` stops nothing: the first line is then empty.

`MCS_RELEASE`, `VERSION`, `MCS_DATA_VERSION` and `LEVEL` (the world's folder) are shared with the jobs through a YAML anchor. `mcs-guard` reads all of these but `VERSION`.

## Running and stopping

itzg handles the game itself:
- `STOP_SERVER_ANNOUNCE_DELAY` warns players in chat before every stop that finds anyone on, including the scheduled backups' and a hold's. By itself the image gives the time in seconds. `STOP_SERVER_DELAY_COMMAND` is the command it runs in place of that warning, and the sample's says it in minutes. Those minutes are only text, so they have to be changed along with the delay.
- `SERVER_RUNNER` starts the image's own runner with an option that skips the warning and the delay when nobody is on. The runner asks the game once, as the stop begins. If the game can't say, for example because it is still starting, the delay runs in full. It also runs to its end when the last player leaves during it, and somebody who joins just after the check is disconnected without a warning. The image has no setting of its own for this yet. It documents `SERVER_RUNNER` for replacing the runner, so check that the game still starts when you move to a newer image. The option needs an image from 2026.11.1 or later.
- `STOP_DURATION` gives the game time to save.
- The `mc-health` health check has a `start_period` long enough for a modded start.

The limits are generous on purpose. A clean stop or a normal start ends as soon as it's done, so the extra time costs nothing:

| Limit | Value |
|---|---|
| `STOP_SERVER_ANNOUNCE_DELAY` | 5 minutes |
| `STOP_DURATION` | 10 minutes |
| the game's `stop_grace_period` | 20 minutes |
| Doco-CD's `restart_timeout` | 25 minutes |
| the health check's `start_period` | 10 minutes |
| Doco-CD's deploy `timeout` | 30 minutes |

Docker's restart policy restarts the game after a crash, and starts it after a reboot, unless it is held. Nothing of ours runs first.

Doco-CD restarts a container that turns `unhealthy`. Left at its default, its `restart_timeout` gives a stop only 10 seconds. The infra repo's [local check](deployment.md#checks) holds both, and `mcs-guard` catches a stop that was cut short anyway.

## Settings

Settings are environment variables on the service they change. The one exception is the schedules of `backup` and `backup-terrain`, which are labels on those jobs. The settings that start with `MCS_` are ours. When a job needs one that is missing or wrong, it stops at once and names the setting. The others belong to itzg (`MEMORY`, for example, is how much memory Minecraft gets) or Doco-CD, and we don't check their values beyond the [local check](deployment.md#checks)'s three rules. `mcs-guard` reads two of the game's, `RCON_PASSWORD` and `LEVEL`: `record-copy` needs `RCON_PASSWORD` to be set, and neither value is checked.

| Service | Settings |
|---|---|
| `minecraft` | the release (above), `LEVEL`, `MEMORY`, `STOP_SERVER_ANNOUNCE_DELAY`, `STOP_SERVER_DELAY_COMMAND`, `SERVER_RUNNER`, `STOP_DURATION`, `PAUSE_WHEN_EMPTY_SECONDS`, `RCON_CMDS_ON_CONNECT=function mcs:join` for the join message, `BROADCAST_RCON_TO_OPS=false` so that operators don't see that command at each join, and `RCON_PASSWORD`, a sops secret; the console's port isn't published on the host. Leave `ENABLE_RCON` at its default, on: without the console there is no join message, and from Minecraft 26.3 on [no backup](mcs-guard.md#before-a-release) either |
| `backup` | the schedule, as the job's cron label with its time zone in it: `CRON_TZ=<time-zone> 0 4 * * *` |
| `backup-terrain` | its schedule, a label like `backup`'s: `CRON_TZ=<time-zone> 0 5 1 * *` in the sample, monthly |
| Doco-CD | `API_KEYS_FILE` (a key with the write role), its port bound to the loopback, and the age key for the repo's sops secrets. `restart_timeout` and the deploy `timeout` are in the stack's `.doco-cd.yaml` |

`mcs-guard`'s own are below. "all" is the six jobs and `restore`. An empty value counts as not set.

| Setting | Jobs that need or use it | Default | What it is and how to write it |
|---|---|---|---|
| `MCS_STORE_ID` | `backup`, `protect`, `undo`, `status`, `restore`, `backup-terrain` | none; has to be set | the ID of the backup store: the 64 digits and letters a to f that `restic cat config` shows as its id. For `backup-terrain` it is the ID of the terrain's own store |
| `MCS_TERRAIN_STORE_ID` | `backup`, `status` | none; optional | the ID of the terrain's store, written like `MCS_STORE_ID`. Setting it says that the server makes terrain backups, which turns on the [terrain's warnings](mcs-guard.md#status); leave it empty without them. In the sample `backup-terrain`'s `MCS_STORE_ID` repeats it through a YAML anchor |
| `MCS_SKIP_PATHS` | all | none; optional | paths inside the folder that holds the world to leave out of backups, comma-separated, such as `logs,cache`. No patterns (`*`, `?`, `[`, `\`), and nothing that leaves out the whole world. It has no effect on what `backup-terrain` saves |
| `MCS_MIN_FREE_DISK` | `backup`, `protect`, `undo`, `restore`, `backup-terrain` | none; has to be set | the free disk a job needs, as a number above 0 and `M`, `G` or `T`, such as `500M` or `20G` |
| `MCS_WARN_IF_NO_BACKUP_FOR` | `backup`, `status` | none; has to be set | how old the newest backup may get before a warning: a length such as `30d` or `36h`, 1 hour or more |
| `MCS_WARN_IF_NO_COPY_FOR` | `backup`, `status`, `record-copy` | none; has to be set | how old the newest offsite copy may get before a warning: a length such as `72h`, 1 hour or more |
| `MCS_WARN_IF_NO_TERRAIN_BACKUP_FOR` | `backup`, `status` | `35d` | how long ago the last good terrain backup may be before a warning: a length such as `35d`, 1 hour or more |
| `MCS_WARN_IF_NO_TERRAIN_COPY_FOR` | `backup`, `status` | `72h` | how long the newest terrain backup may wait for its offsite copy before a warning: a length such as `72h`, 1 hour or more |
| `MCS_RELEASE` | all | none; optional | the running release's ID: letters, digits, `.`, `_` and `-`, with a letter or digit first. It is empty until the server's first release, and while it is empty, `protect` takes a missing world as a new server's |
| `MCS_DATA_VERSION` | all | none; optional | the world format the release writes: Minecraft's data version, a positive whole number such as `4671` |
| `MCS_KEEP_DAILY` | `backup` | none; has to be set | how many daily backups to keep: a whole number from 1 to 65535 |
| `MCS_KEEP_WEEKLY` | `backup` | none; has to be set | how many weekly backups to keep: a whole number from 0 to 65535 |
| `MCS_KEEP_MONTHLY` | `backup` | none; has to be set | how many monthly backups to keep: a whole number from 0 to 65535 |
| `MCS_KEEP_RELEASES` | `backup` | `3` | how many of the latest releases keep their protected backup: a whole number from 1 to 65535 |
| `MCS_PROTECT_FOR` | `backup` | `30d` | how long a backup stays protected: a length of 1 day (`1d`) or more |
| `MCS_NEXT_RELEASE` | `protect` | none; optional | the ID of the release asked for, shaped like `MCS_RELEASE`; empty when none is asked. Set by the hold commit |
| `MCS_NEXT_VERSION` | `protect` | none; has to be set with `MCS_NEXT_RELEASE` | that release's Minecraft version, in the same shape. Set by the hold commit |
| `MCS_NEXT_DATA_VERSION` | `protect` | none; has to be set with `MCS_NEXT_RELEASE` | that release's data version, a positive whole number. Set by the hold commit |
| `MCS_ACCEPT_CUT_STOP` | `protect` | none; optional | `true` to go on after a stop that was cut short, or empty. Set by the hold commit |
| `MCS_UNDO_ID` | `undo` | none; optional | the ID of the undo asked for: letters, digits, `.`, `_` and `-`, with a letter or digit first. Set by the hold commit |
| `MCS_UNDO_TO` | `undo` | none; has to be set with `MCS_UNDO_ID` | the release to go back to, in the same shape. Set by the hold commit |
| `RCON_PASSWORD` | `record-copy` | none; has to be set | the game console's password, the same sops secret as the game's |
| `LEVEL` | all | `world` | the world's folder, the game's own setting with the game's default. It may start with `/data/` |
| `TZ` | `backup` | UTC; optional | the time zone of the backup's date in the join message, such as `America/New_York`. It isn't checked: an unknown name counts as UTC. It doesn't set the schedule's time zone, which is in the schedule's label |

---

Next: [mcs-guard →](mcs-guard.md)
