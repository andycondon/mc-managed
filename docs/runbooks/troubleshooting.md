# Troubleshooting

Each warning and failure that `mcs-guard`, `mcsctl` or `mcplay` can report, what it means and what to do. Run
`mcsctl status` to see how the server is and what needs attention.

To look a message up, search this page for its fixed words. A `…` stands for what changes,
such as a number or a folder, so search for the words on either side of it. A message with
several colons was built up from parts: start from its last part.

In the commands, `<store>` is the folder of the backup store on the host, and `<world>` the
world's folder. A job's settings are in the game's compose file in the infra repo.

To read the jobs' log, run this on the host. Doco-CD deletes a job's container when the job
ends, so `docker logs` doesn't have it:

```sh
journalctl -n 50 -t mcs-guard
```

## Warnings

### The game is down (`game-down`)

```text
the game is down
, and its last stop was cut short, as after a crash
```

**Means:** The game isn't running, and no job or hold meant it to be down. The second line says it didn't stop cleanly.

**Do:** See [crashing-game.md](crashing-game.md). After a cut stop, look over the world once the game is up.

### The game doesn't answer (`unhealthy`)

```text
the game is still starting, or stuck: it has its world open, and doesn't answer
```

**Means:** The game has its world open and doesn't answer.

**Do:** Wait a few minutes and run `mcsctl status` again. When it still doesn't answer, see [crashing-game.md](crashing-game.md).

### The game is held (`held`)

```text
the game is held: a release or undo is going on, or didn't finish. If none is going on, run the same command again to finish it
```

**Means:** A release or undo is going on, or stopped part way, and the game stays stopped until it is finished. A new host also says this until its first release.

**Do:** Let one that is going on end. Otherwise see [stuck-hold.md](stuck-hold.md).

### The last backup, protected backup or undo failed (`backup-failed`)

```text
the last … failed
```

**Means:** The last run of the named job didn't finish. The words after the colon say why.

**Do:** Look those words up on this page, put the cause right, and run the job again, such as
with `mcsctl backup`.

### The backup or the offsite copy is missing or too old (`backup-old`, `copy-old`)

```text
there is no backup
the newest backup is too old
there is no offsite copy
the newest offsite copy is too old
```

**Means:** The newest backup, or the newest offsite copy, is older than the limit, or there
is none yet.

**Do:** For a backup, run `mcsctl backup` and put right whatever it reports. For a copy, see
that the Mac that makes it is on, that `mcsctl watch` runs there about hourly and that it
reaches the host.

## The backup store

### The backup store is missing (`no-store`, `store-missing`)

```text
the backup store is missing
the store is missing
restic finds none in its folder
```

**Means:** There is no store in the folder the jobs use. The backup job can't start without
the store, so the join message can't show it and keeps its old dates. `mcsctl status` shows it.

**Do:** Look for the old store first: a disk that isn't mounted, or a folder that was moved or
renamed. Never make a new store in its place before you have looked for the old one. When it
is gone for good, see [lost-host.md](lost-host.md) for getting it back from the offsite copy.

### The store isn't the expected one (`wrong-store`)

```text
the backup store isn't the expected one
the store isn't the expected one: its ID is …, and MCS_STORE_ID is …
```

**Means:** The folder holds a store, and it isn't the one the jobs were set up with.

**Do:** Compare `restic -r <store> --insecure-no-password cat config` with `MCS_STORE_ID`. Put
the right store in the folder, or change the setting only when you meant to change stores.

### The backup store is damaged (`damaged`)

```text
the backup store is damaged
the store is damaged
```

**Means:** restic found data in the store that it can't trust.

**Do:** Run `restic -r <store> --insecure-no-password check` to see what is damaged, and keep
the offsite copy as it is until you know. See [lost-host.md](lost-host.md) to bring the store
back from that copy.

### The store can't be read

```text
the backup store can't be read
The backups aren't known
the backups that restic snapshots lists can't be read
restic snapshots doesn't say which backup is the newest
restic stats doesn't say how big the backup is
restic tag changed … of … backups
restic cat config doesn't say what the store's ID is
restic … failed with exit code …
restic … doesn't say how it went
the store doesn't list the backup …, which holds the world
restic stats doesn't say how much room the backups take up
it doesn't say why
```

**Means:** restic couldn't do what was asked of the store, or answered in a way that wasn't
expected. When the message is `it doesn't say why`, restic then gave no reason, so the check
of the store is where to start.

**Do:** Read the job's log for restic's own words, and run
`restic -r <store> --insecure-no-password check`. Check that the jobs' user can read and write
the store's folder.

### The store is in use

```text
restic …: the store was still in use after …
the store is in use
```

**Means:** Another restic held the store for the whole time this one waited.

**Do:** Wait for the other job or copy to end, and run this one again.

## A backup, undo or restore that didn't happen

### A job refused or failed (`other`)

```text
its log says why
the backup refused
the backup failed
protect refused
protect failed
undo refused
undo failed
restore refused
restore failed
refused
failed
failed part way
the job's log there says why
…: … can't be run
…: … was stopped
```

**Means:** The job ended without doing its work. `refused` means it changed nothing.

**Do:** Look up the words after the colon. When the report only points to the log, read the
job's log, put the cause right and run the job again.

### Nothing was asked of the job (`not-asked`)

```text
nothing was asked of it
nothing was asked for: no next release is set
nothing was asked for: no undo is set
```

**Means:** A protected backup or an undo ran with no release or undo set for it.

**Do:** Nothing is wrong if you ran the job by hand. Start it with `mcsctl release <version>`
or `mcsctl undo`, which set what it needs.

### The game was still running (`running`)

```text
the game was still running
the game is still running
The game holds its world's lock, but …
```

**Means:** The job needs the game stopped, or the game has its world open and doesn't answer.

**Do:** Stop the game and run the job again. When the game should be running, check its log.

### The game's last stop was cut short (`cut-short`)

```text
the game's last stop was cut short
the game's last stop was cut short, so the world may be only half saved
the last stop was cut short: the game's log doesn't show the world saved after the stop began, so the world may be only half saved
```

**Means:** The game was stopped before it said the world was saved.

**Do:** Start the game, look over the world, and stop it cleanly, then run the job again.
Setting `MCS_ACCEPT_CUT_STOP` to `true` lets a protected backup step pass with no backup.

### It can't tell which Minecraft saved the world (`unknown`)

```text
it can't tell which Minecraft saved the world
The world's version isn't known
level.dat is missing from …, which isn't empty
it doesn't start as a level.dat does
it doesn't say which version saved it
it is nested too deep
it has a value of the unknown kind …
it has a list of nothing
it has an array of less than nothing
```

**Means:** The world's `level.dat` is missing or can't be understood.

**Do:** After a release, the game stays held. Look at the world before the game starts on it: see
[stuck-hold.md](stuck-hold.md#look-at-the-world-first). Otherwise check `<world>/level.dat`. If it is
damaged, restore the world from a backup: see [restore.md](restore.md).

### There is no world

```text
there is no world
there is no world in …, and the server has had a release, so there should be one
there is no world in … to put the join message in
```

**Means:** The world's folder is not there, is empty, or holds only the join message's datapack and
the lock file.

**Do:** On a server that has never had a world, start the game once. After a refused release, don't
start the game: see [stuck-hold.md](stuck-hold.md#look-at-the-world-first) first. Otherwise check the
folder the job is given, and see [restore.md](restore.md).

### A newer Minecraft saved the world (`newer`)

```text
a newer Minecraft saved the world
the world is newer than the release: Minecraft … (data version …) saved it, and the release has … (data version …)
```

**Means:** The release asked for is older than the one that last saved the world.

**Do:** Choose a release with that Minecraft or newer, or go back with `mcsctl undo`: see
[undo.md](undo.md).

### There is nothing to undo (`nothing-to-undo`)

```text
the release to go back to has no protected backup
there is nothing to undo: the store has no protected backup of the release …
```

**Means:** The store holds no protected backup made for that release.

**Do:** Name another release to `mcsctl undo`, or restore a backup: see [restore.md](restore.md).

### There isn't enough free disk (`out-of-room`)

```text
there isn't enough free disk
there isn't enough room: the disk has … free, the backup needs …, and MCS_MIN_FREE_DISK keeps …
```

**Means:** The job would leave less free disk than `MCS_MIN_FREE_DISK` keeps.

**Do:** Free space on the host's disk, then run the job again.

### An undo couldn't finish (`undo-failed`)

```text
it couldn't finish, so run it again
the undo couldn't finish; running it again does
the undo can't be finished: … is in the way of …
the undo can't be finished: … is missing, and so is …
the unfinished copy of the world can't be removed
the world can't be moved aside
the folders of the undo can't be read
the restored world can't be put in place
```

**Means:** The undo started changing the world's folders and stopped part way.

**Do:** Keep the game stopped and run `mcsctl undo` again. When a folder is in the way, move it
aside, without deleting it. When both named folders are missing, move the `<world>-before-…`
folder back to `<world>`. See [undo.md](undo.md).

### A backup couldn't be restored into a folder

```text
no backup was named: give its ID, or the start of it
the store has no backup …
more than one backup starts with …: give more of its ID
the folder for this backup is already there
```

**Means:** The restore job couldn't tell which backup you meant, or the backup's folder is there
from an earlier restore, which may have been cut off part way.

**Do:** Give more of the ID of a backup the store has. Use the folder that is there only if an
earlier restore finished and printed its name. Otherwise it may hold only part of the backup, so
delete that folder, `<LEVEL>-restored-<first 8 of the ID>`, and run the restore again:
[restore.md](restore.md#restore-it-beside-the-world) has the command.

## The host's files and the game

### A file or folder of the server can't be used

```text
the world's lock can't be opened
the world's lock can't be taken
the world's lock can't be asked about
the game's log can't be opened
the game's log can't be read
… can't be read
the world's folder can't be read
restic … couldn't read all of the world
the free room on the disk of … can't be read
the folder for the backup can't be made
the unfinished copy of the backup can't be removed
```

**Means:** A job couldn't read or write something it needs.

**Do:** Check that the folder is there and mounted, that the jobs' user (1000) can read and
write it, and that the disk isn't full. Then run the job again.

### A record of the runs or copies can't be kept or read

```text
how this backup ended couldn't be recorded
how this undo ended couldn't be recorded
the record of the last runs, …, can't be read
the report can't be written
there is no record of an offsite copy in the exchange folder
the record of the newest offsite copy, …, can't be read
it is in format …, and this program knows none newer than …: this program needs updating
it has no format number
it has no body
```

**Means:** One of the files that carry what happened is missing, damaged or newer than the
program that reads it.

**Do:** When `mcplay` or `mcsctl` said that it needs updating, run `mcplay update` or
`mcsctl update`, for the one that said it. When `mcs-guard` said it, in a job on the server, put the
newer image's `image:` line in the compose file, commit and push. That line comes from step 4 of
[Keys, secrets and the image](setup-server.md#keys-secrets-and-the-image). Otherwise check the named
folder's permissions and free disk, and run the job again. A missing copy record appears after the
next offsite copy.

### The join message wasn't updated

```text
the join message couldn't be written
the running game couldn't be told, so its join message has the offsite copy's new date from its next start
the game's console answered …
```

**Means:** The backup or copy is fine, and the message players see may show older dates.

**Do:** Nothing, if the game is about to restart. Otherwise see the next entry.

### The game can't be reached

```text
the game can't be reached
the game doesn't answer
what answers isn't a Minecraft server
the game's console can't be reached
the game's console doesn't answer
what answers isn't a Minecraft server's console
the game's console refused the password: RCON_PASSWORD has to be the one the game has
```

**Means:** A job couldn't talk to the running game.

**Do:** Check that the game is up, and that the job has its address and the same
`RCON_PASSWORD`. See [crashing-game.md](crashing-game.md) when it won't stay up.

## Settings

### A job's setting is wrong

```text
the … job's settings in the host's compose file need putting right
… isn't set
… isn't set, though … is
MCS_SKIP_PATHS has …, which would leave the world out of its backups
… is …, which isn't a store's ID: use the 64 digits and letters a to f that `restic cat config` shows as its id
… has …, which isn't a path inside the folder that holds the world: write them like logs,cache
… is …, which isn't an amount of disk: write it like 500M or 20G
… is …: use true, or leave it empty
… is …, which isn't a length of time: write it like 30d or 36h
… is …: use … or more
… is …: use a whole number from … to …
… is …, which isn't a data version: use Minecraft's number for its world format, such as 4671
… is …: use letters, digits, ., _ and -, with a letter or digit first
```

**Means:** The job didn't start, because a setting named in the message is missing or wrong.

**Do:** Put that setting right in the compose file in the infra repo, run `make check`, commit and
push, and once Doco-CD has deployed it, run the job again. See [setup-server.md](setup-server.md).

## The host and Doco-CD

### mcsctl can't reach the host over ssh

```text
mcsctl can't reach
ssh can't connect or log in: check that it is on, and the ssh-name setting
ssh to it was stopped, since it took too long: check that it is on, and the ssh-name setting
check that ssh is installed on this machine
```

**Means:** `mcsctl` couldn't get to the host, so it did and saw nothing there.

**Do:** Check that the host is on and that `ssh <ssh-name>` logs in from this Mac without asking for anything. `mcsctl config` shows the settings.

### Doco-CD doesn't answer or refuses

```text
Doco-CD on it doesn't answer: check that it is running, and the api-port setting
Doco-CD on it didn't answer in time: check that it is running, and its log there
Doco-CD on it refused the API key (HTTP …): it needs one with the write role
Doco-CD's answer can't be read
Doco-CD on it wouldn't list its jobs (HTTP …)
Doco-CD's list of jobs can't be read: check the api-port setting
it has no curl, which mcsctl needs there
```

**Means:** The host answers, and `mcsctl` couldn't use Doco-CD or what it needs there.

**Do:** Check that Doco-CD runs on the host and read its log. Check the `api-port` setting and the key in `doco-cd-api-key`, and install curl on the host when it is missing.

### A job on the host didn't start, end or say how it went

```text
Doco-CD on it has no status job for the game's stack: check the stack setting
Doco-CD on it has no … job for the game's stack: check the stack setting
its status job didn't end within …: Doco-CD may be busy with a deploy, so try again in a few minutes
its status job failed (HTTP …): the job's log on it says why
its … job didn't end within …: another job or a deploy may be ahead of it
its … job failed (HTTP …): the job's log on it says why
Doco-CD on it wouldn't start the … job (HTTP …)
Doco-CD on it started the job, but its answer can't be read
Doco-CD on it no longer knows the job, as after a restart
Doco-CD on it wouldn't say how the job is (HTTP …)
Doco-CD's answer on how the job is can't be read
Doco-CD on it says that the job is …, which mcsctl doesn't know
Doco-CD on it says that the job …, but there is no report since
the job may not have started
contact was lost while the job ran
```

**Means:** Doco-CD didn't run the job, or `mcsctl` lost track of it.

**Do:** Check the `stack` setting. Otherwise read the job's log on the host, wait for other jobs and deploys to end, and check `mcsctl status` before running the command again.

### There is no new report from the host

```text
The … job is running on …, so there is no new report until it ends
There is no new report from
There is no earlier report to show
mcsctl can't tell whether the game is held
its exchange folder has no report that this login can read: check the exchange-folder setting
its report can't be read
this login can't write in its exchange folder: check the exchange-folder setting, and who may write there
the one it gave is from before the job: check the exchange-folder setting
it gave the last one again: check the exchange-folder setting
```

**Means:** `mcsctl` has no fresh report, so what it shows is older or nothing.

**Do:** While a job runs, wait for it. Otherwise check the `exchange-folder` setting and that this login can read and write that folder on the host.

## A release, undo or backup from mcsctl

### Nothing was changed

```text
mcsctl can't reach …, so nothing was changed
mcsctl can't tell whether a release or undo is unfinished, so nothing was changed
it isn't known which backups there are, so nothing was changed: run it again once … gives a new report
nothing was changed
nothing was committed
nothing was committed, and the game isn't held
`mcsctl release <minecraft-version>` changes what runs without going back
```

**Means:** `mcsctl` stopped before it changed anything.

**Do:** Look up the rest of the message, put the cause right and run the command again.

### A release or undo is unfinished and the game is held

```text
`…` is unfinished and has the game held, so nothing was changed: run it again to finish it
The game stays held. Run `…` again to finish it
The game stays held. Look at the world before the game starts on it, as docs/runbooks/stuck-hold.md in the mc-managed repo says. Once it can be read, run `…` again to finish it
The game stays held. Put the world back before the game starts, or it makes a new one in its place: docs/runbooks/stuck-hold.md in the mc-managed repo says how. Then run `…` again to finish it
The game stays held. Put the world back, or look at it, before the game starts on it or makes a new one: docs/runbooks/stuck-hold.md in the mc-managed repo says how. Then run `…` again to finish it
The game stays held. If this release can't go ahead any more, set the game's replicas back to 1 in the infra repo, and commit and push that: the current release then comes back
The game stays held. Once they are in that history, run `mcsctl undo …` again to finish it
An earlier undo has already changed the world, so the current release must not start on it
```

**Means:** The game is stopped on purpose until the named command ends well.

**Do:** Put the cause right and run the same command again: see [stuck-hold.md](stuck-hold.md), which also says how to lift the hold by hand. Do that only for a release that can't be finished, or for an undo that was refused. Never lift it by hand after an undo that failed part way, whose result isn't known, that didn't start again, that is done but couldn't be committed, or with "An earlier undo has already changed the world", nor for a refused undo when an earlier run of it ended in one of these ways. When the message says to look at the world, or to put it back, [do that first](stuck-hold.md#look-at-the-world-first), and lift the hold only once a good world is in place.

### The hold may or may not be in place

```text
it isn't known whether the game is held
The hold may have reached the host all the same. If the game stops, run `git pull` in the infra repo's clone, then `…` again
It may have been pushed all the same, so run `git pull` in the infra repo's clone first
The hold may be in that commit, so the game may stop later. Run `…` again: it pushes the hold, and goes on from there
the hold wasn't applied in time
```

**Means:** A commit that holds the game may have reached the host, or the host hasn't applied it yet.

**Do:** Do what the message says: `git pull` in the infra repo's clone when it asks, then run the same command again. See [stuck-hold.md](stuck-hold.md).

### A protected backup or an undo didn't end well

```text
it isn't known how … went
didn't start
didn't start again
left no record of how it went: Doco-CD's log there may say why
left no record of how it went, and there is no world, or it can't be read: Doco-CD's log there may say why
ran for an earlier attempt
is done, but Doco-CD there says that the job failed: its log says why
mcsctl was stopped before the job was done
mcsctl was stopped
```

**Means:** The job didn't start, failed after it ran, or its result isn't known.

**Do:** Read Doco-CD's log on the host, check `mcsctl status`, and run the same command again. After "there is no world, or it can't be read", the world has to be back before that, unless the server has never had one: see [stuck-hold.md](stuck-hold.md#look-at-the-world-first). After an undo, don't lift the hold by hand: see [stuck-hold.md](stuck-hold.md).

### A step was done, and what follows it failed

```text
the undo on … is done, but it couldn't be committed
the protected backup on … is done, but the release couldn't be committed
`…` is committed, but the game isn't known to be up
`mcsctl status` shows how it is
it wasn't up in time
The current release couldn't be brought back
The hold is lifted, so the current release comes back by itself
```

**Means:** The message says how far the release or undo got.

**Do:** Run `mcsctl status`. When the hold is lifted or the change is committed, wait for the game and see [crashing-game.md](crashing-game.md) if it stays down. Otherwise run the same command again: see [stuck-hold.md](stuck-hold.md).

### A backup asked for with `mcsctl backup` didn't end well

```text
it isn't known how the backup on … went
`mcsctl status` shows the last backup
the backup on … didn't start
the backup on … refused
the backup on … failed
the backup on … failed, and mcs-guard has no record of it, so it may not have run at all: Doco-CD's log there says why
Doco-CD on … says that the backup succeeded, but mcs-guard has no record of it: the job's log there says more
mcs-guard on … says that the backup is done, but its report shows no such backup: see `mcsctl status`
the world on … is backed up, but Doco-CD there says that the job failed, so the game may not be running again: see `mcsctl status`
```

**Means:** The message says whether the world was backed up.

**Do:** Run `mcsctl status` to see the last backup and whether the game runs. Read the job's log on the host, put the cause right and run `mcsctl backup` again.

### The stop was cut short and a release can go without a backup

```text
`mcsctl release … --accept-cut-stop` goes ahead without a backup
```

**Means:** The game didn't stop cleanly, so no backup can be trusted to hold the whole world.

**Do:** Start the game, look over the world, stop it cleanly and release again. Use the option only when you accept having no backup of the latest world.

### An undo has nothing to go back to

```text
there is no protected backup from an earlier release, so there is nothing to go back to
is the current release already, so there is nothing to undo
the release … has no protected backup, so an undo can't go back to it
these have one
the pins of the release … aren't in the infra repo's history, so mcsctl can't go back to it: `git pull` in the repo's clone may bring them
```

**Means:** The release asked for can't be gone back to.

**Do:** Name a release that has a protected backup, or run `git pull` in the infra repo's clone when the message says so. See [undo.md](undo.md).

## The infra repo and its clone

### git or the clone is in the way

```text
git … in the infra repo's clone
git … failed in the infra repo's clone
has edits that aren't committed: commit them, or put the file back
nothing was committed in the infra repo
the commit may still be in the infra repo's clone, not pushed
nothing was pushed, because the infra repo has commits that its clone here doesn't: run `git pull` in the clone first
```

**Means:** `mcsctl` couldn't read the infra repo's clone, or couldn't commit and push its change in it.

**Do:** Go to the clone, `<infra-clone>`, and do what the message says. Check with `git status` that nothing is left over, and push a commit that is still there, or drop it, before running the command again.

### The infra repo's own check refused the change

```text
the infra repo's own check, `make check`
the infra repo's own check, `make check`, refused the commit
```

**Means:** The repo's check didn't run, or found a rule that the change breaks.

**Do:** Run `make -C <infra-clone> check`: it prints which rule it was and, for a version change with no hold before it, how to override it. A release goes through `mcsctl`, not the override.

### The game's compose file can't be used

```text
git can't read the game's compose file, as last committed, in the infra repo's clone: check the infra-clone and compose-file settings
the game's compose file in the infra repo can't be read
the game's compose file in the infra repo has no … service: check the compose-file setting
the … service's environment in the infra repo can't be read
the … service's volumes in the infra repo can't be read
the game's compose file in the infra repo has no image for the game
the game's compose file in the infra repo needs … written in place, as `key: value` lines
the game's compose file in the infra repo doesn't set … for the game: write it as `…: ""`, and `mcsctl release` fills it in
the game's compose file in the infra repo has to set TYPE to FABRIC, and MODRINTH_DOWNLOAD_DEPENDENCIES to none
MCS_DATA_VERSION in the game's compose file in the infra repo is …, which isn't a number
MODRINTH_PROJECTS in the game's compose file in the infra repo has …: write each mod as project:version, or as project alone to have it pinned, with commas between
the … service in the game's compose file in the infra repo has to mount the store at … from a folder on the host, written as its full path
the … service in the game's compose file in the infra repo doesn't set MCS_STORE_ID
of the … service in the game's compose file in the infra repo is …: use a whole number from … to
of the … service in the game's compose file in the infra repo is …: use a length of time of 1d or more
mcsctl can't hold the game: write `replicas: 1` in the game's own deploy section, in its compose file in the infra repo
mcsctl can't lift the hold in the game's compose file in the infra repo: write the game's replicas in its own deploy section
the … service in the game's compose file in the infra repo has no … of its own: write `…: ""` in its environment section
mcsctl can't clear … in the game's compose file in the infra repo: write it in the … service's own environment section
mcsctl can't change line … of the game's compose file in the infra repo: write its value plainly, on one line
```

**Means:** The compose file isn't written the way `mcsctl` can read and change it.

**Do:** Change the file as the message says, commit and push, and run the command again. See [setup-server.md](setup-server.md).

## Versions and mods

### A release can't go ahead with these versions

```text
Minecraft … can't be released with these mods, so nothing was changed
has no stable version for Minecraft … and Fabric
has the licence …, which isn't in the allowed-licences setting
Mojang lists no such release
Mojang has no server file or no Java version for it
Docker Hub has none
Fabric has none
there is no stable one
the Fabric launcher: there is no stable one
```

**Means:** A version or mod that the release needs isn't there, or its licence isn't allowed.

**Do:** Choose another version, or wait for the missing one to be published. Drop the mod, or allow its licence with `mcsctl config set allowed-licences <licences>`. See [release.md](release.md).

### A site or a downloaded file can't be used

```text
there is no such thing
answered
the answer can't be read
answered with too much
it is for
the version record in the server file of
it has no data version
```

**Means:** Mojang, Docker Hub, Fabric or Modrinth didn't give what was asked, or gave something else.

**Do:** Check the mod names in the compose file, then try again later.

## Packs and starting the game

### There is no set for a launch to use

```text
this Mac has no pack called …: add a set's file that you were sent with `mcplay add`, or make one as … says…
… has no set for Minecraft …, which the server runs, so the game wasn't started. It is time to make one: follow …
```

**Means:** A launch found nothing it could start the game with, and changed nothing.

**Do:** For a set's file that you were sent, add it with `mcplay add`. Otherwise, for a
missing set or pack, follow [`docs/runbooks/client-packs.md`](client-packs.md), which goes on to the
game starting and the other Macs.

### There is no set to try

```text
it names no file
… can't be tried: …
```

**Means:** `mcplay --try` was given no file, or a file it can't use, and nothing was changed.

**Do:** Give `--try` the path of the set's file, written by [`docs/runbooks/client-packs.md`](client-packs.md).
When the file can't be tried, what follows says why: a file that isn't there needs writing, a pack's name has no
`/` in it, and a set that can't be used goes back to the agent that proposed it.

### The server doesn't answer when asked what it runs

```text
nothing can be reached at the game address
the connection ended before an answer came
no answer came in time
the server says it runs a Minecraft version that can't be read
the server doesn't answer, so the game starts as the last launch left it
the server doesn't answer, so this uses the versions that are the set's own: …
the server doesn't answer, and … was never launched here: launch it once while the server answers
```

**Means:** `mcplay` asked the game at this Mac's game address which versions the server runs, and got no answer, or
one whose Minecraft version can't be read. The server may be off, starting, or held for a release or an undo, or the
address may be wrong. A launch then starts the game unchanged, as the last launch left it. A pack that was never
launched on this Mac has nothing to start, so the launch stops. A try starts the set in its file with the versions
that are the set's own, and doesn't join the server.

**Do:** Check the network and this Mac's game address, the one you type in Minecraft, and launch again once the
server is back. When it says that what answers isn't a Minecraft server, or that its Minecraft version can't be
read, check the address.

### A launch lacks a pack or a game address

```text
no pack is named: name one, as in `mcplay <pack>`, or set this Mac's own with `mcplay config set pack <name>`
this Mac has no game address to join: set it with `mcplay config set game-address <address>`
```

**Means:** `mcplay` doesn't know which pack to start, or where the server is, and changed nothing. About the
address, it means that `mcplay` couldn't ask for it: nobody could type one, or the answers ended.

**Do:** Name the pack, or set it with `mcplay config set pack <name>`. For the address, run `mcplay` in a Terminal
window and type what players type in Minecraft, or set it with `mcplay config set game-address <address>`. That
command also puts right a wrong address typed at the first start.

### A pack's set can't be used

```text
the set of … for Minecraft … on this Mac can't be used
the packs on this Mac can't be read
it doesn't say which Minecraft version it is for, such as 1.21.11
it is for Minecraft …, and its file is named for …
it doesn't say which Fabric loader it was picked against
it has an empty Java argument
it has the Java argument …, which a set can't have: the game's memory and its Java are each Mac's own
item … has the project …, which isn't a name or an ID on Modrinth
… has the kind …: use mod, shader or resource-pack
… is in the set twice
… takes the server's version, so it has to be a mod, and has no sha512 or fileName of its own
… takes the server's version, and pickedAgainst doesn't say which that was
… has the version …, which isn't a version's ID on Modrinth
… needs a sha512 of 128 digits and small letters a to f
… has the fileName …, which isn't a plain file name
… has the same fileName as another …
what is left out needs both a project and a why
starting setting … has the path …, which isn't a plain path inside the game's config folder
… is in the starting settings twice
the starting setting … has no text
```

**Means:** The set's file has a mistake or can't be read, so the set can't be used. When the message says on this Mac,
it is the one in `mcplay`'s own folder, under `packs`, which is what `mcplay` reads. A file given to `--try` is named
in the message that says it can't be tried. The packs on this Mac can't be read when that folder, or a folder in it,
can't be: `mcplay` reads it. A release reads the same folder for its warning, and says the same when it can't.

**Do:** On this Mac, add a set file that is right with `mcplay add`: a corrected one from the agent, or from
whoever sent it. Or put right what the message says about the folder. Run `mcplay update` when the message says
the program needs updating.

### A set's file can't be added

```text
… can't be added to the pack …
… isn't a pack's name: use a name with no / in it, no space at either end, and no - or . at its start
there is already a pack called …, and a Mac's disk takes … as the same folder: use the name it has
there is already a file … for a version that differs from … only in capitals: when … is the right one, remove that file and add this one again
… can't be a pack's name, because mcplay has a command of that name: add the set to a pack with another name
the file may need a newer mcplay: run `mcplay update` and add it again
```

**Means:** Nothing was added, and the pack's sets are as they were. The rest of the message says what is wrong: with the
file, with the set in it (as under "A pack's set can't be used"), with the pack's name, or with a file that is there
already.

**Do:** When the message says that the file may need a newer `mcplay`, run `mcplay update` and add the file again. When
`mcplay` is already the newest, ask whoever sent the file for a corrected one. Otherwise put right what the message says
and add the file again. When the set in it has a mistake, ask whoever sent the
file for a corrected one. When a file there differs only in capitals, remove it if the version in the sent file is the
right one.

### A release warns about packs

```text
packs with no set for Minecraft …: …. Nobody can play with a pack named here after the release until its set is made. To make it first, answer no and follow …
packs with no set for Minecraft …: …. Nobody can play with a pack named here after the release until its set is made. The game is held, so make it after the release, by following …
it can't be told which packs have no set for Minecraft …
```

**Means:** The first two name the packs on this Mac that have no set for the version that the release moves to. The
second of them shows when the game is already held, as when an unfinished release is run again. The third says that this
Mac's packs couldn't be read, so there is no telling which packs lack a set. None stops the release: `mcsctl release`
still asks for your yes.

**Do:** When the game isn't held and you want the sets before the server moves, answer no and follow
["Before a release"](client-packs.md#before-a-release). Otherwise answer `y`. For the last warning, when the game
isn't held, put right what the rest of the message says, as under
["A pack's set can't be used"](#a-packs-set-cant-be-used), and run the release again, or answer `y` if the packs can
wait.

When the game is held, don't answer no: the game stays down, and `mcplay` gets no answer from it, so it starts
a game as it was last left, or stops for one never launched there. Answer `y`, so that the release finishes and the
game comes back. Then make the sets, by ["Make the set"](client-packs.md#make-the-set).

### A set can't be matched to what the server runs

```text
Modrinth can't say which mods the server has, so nothing in the game was changed
the set takes the server's version of …, and the server gives no version of it: give it a version in the set
```

**Means:** What the server answered couldn't be matched to the set, so the game wasn't changed. Either Modrinth
didn't say which mods the server's versions are of, or the set shares a mod that the server doesn't have.

**Do:** For the first, launch again once Modrinth answers. For the second, it depends on where the set came from.
After a try, nothing was added: give the message to the agent, and try the file it gives next, by
[When the try fails](client-packs.md#when-the-try-fails). For a set that was added, get a corrected file from the
agent, in which the mod has a version. Try it, add it with `mcplay add` and
[send it to the other Macs](client-packs.md#send-it-to-the-other-macs) that play the pack.

### The server gives no versions that can be read

```text
the server gives no versions mcplay can read, so this uses the ones the set was picked against
```

**Means:** The server answered, but its answer doesn't list the versions it runs in a form that `mcplay` knows. The
launch goes on, with the Fabric loader and shared mods that the set was picked against.

**Do:** Nothing, when the game joins. When it doesn't, check that the server's description gives its versions, and
run `mcplay update`. The owner's next release writes the versions line.

### A file of the set can't be had or trusted

```text
… can't be had from Modrinth, so nothing in the game was changed
… doesn't match its hash, so nothing in the game was changed
…: version … of … has no file on Modrinth with the set's sha512
version … of … has no file on Modrinth
… has the file … on Modrinth, which isn't a plain file name
… has no sha512 on Modrinth
… would come from …, which isn't Modrinth's site for files
… and … would both be the file …
```

**Means:** Modrinth didn't give a file, or what it gave or the set asks for can't be used. Nothing in the game
was changed.

**Do:** Launch again once Modrinth answers; that also gets a file that didn't match its hash afresh. When the
message comes back, get a mended file from the agent: with another version or the right sha512, or without one of
the two items that would be one file. Try it, add it with `mcplay add` and
[send it to the other Macs](client-packs.md#send-it-to-the-other-macs) that play the pack.

### A file or an instance is in the way

```text
… is in the way: mcplay didn't install it, and the set of … has a file of that name. Move or rename yours, then launch again
… is in the way: mcplay didn't make that instance, so it isn't changed. Rename or remove its folder, then launch again
```

**Means:** Something of your own is where a launch would put its own, so the game was left as it was.

**Do:** Move or rename your file, or the instance's folder, then launch again. Renaming the folder keeps what is
in it.

### The game is already running

```text
the game of … is already running, so nothing was changed: quit it, then launch again
```

**Means:** The instance has something to change, or a first try is to copy it, and a running game is never changed
or copied.

**Do:** Quit the game, then launch again.

### Prism Launcher's files can't be used

```text
Prism Launcher has no folder on this Mac: install it, open it once and sign in, then launch again
Prism Launcher's folder can't be read
Prism Launcher's instance can't be looked for
Prism Launcher's instance can't be made
Prism Launcher's file … can't be used
it is in format …, and mcplay knows only 1.2 and 1.3
it is in format …, and mcplay knows only format 1
mcplay's record of the instance, …, can't be read
the instance of … can't be copied
… is neither a file nor a folder
… is a link that leads back into a folder that is being copied: remove it, then launch again
```

**Means:** `mcplay` can't find, read or write what Prism Launcher keeps, or its own record in the instance.

**Do:** Install Prism Launcher, open it once and sign in when it has no folder. Run `mcplay update` for a format it
doesn't know. Otherwise check the file or folder named. When the record or an instance's file is damaged,
rename the instance's folder, launch again to make a new one, and copy your worlds and settings across.
When a first try can't copy the everyday instance, put right what the message names, such as a full disk or a
link in the instance's folder, and try again.

### It can't be told which programs are running

```text
mcplay can't tell which programs are running
ps failed with exit code …
```

**Means:** `mcplay` asks `ps` whether the game or Prism Launcher is running, and got no answer, so it didn't go on.

**Do:** Launch again. When it keeps failing, run `ps -axww` in Terminal to see what it says.

### The game is only partly updated

```text
the game of … is only partly updated: launch again to finish it
```

**Means:** The files had all come from Modrinth, but changing the instance failed partway.

**Do:** Put right what the rest of the message names, such as a full disk, then launch again.

### The game didn't start

```text
the game didn't start: look at Prism Launcher's window for why
the game didn't start, and Prism Launcher has closed: open it and look at its window for why
Prism Launcher can't be opened, so install it and launch again
open failed with exit code …
```

**Means:** `mcplay` asked Prism Launcher to start the game, or tried to, and saw no game running.

**Do:** Look at Prism Launcher's window, sign in to Microsoft there if it asks, and let it finish a download,
then launch again. Install Prism Launcher when it can't be opened.

## The offsite copy

### The offsite copy wasn't made or finished

```text
the offsite copy failed
the offsite store has every backup, but it isn't trimmed and checked
the backups that restic forget would keep can't be read
the host's store has no backup to copy
is missing: check
isn't the expected one: its ID is …, and … is
```

**Means:** The message says which store is at fault and how far the copy got. When it ends in `the backups that restic forget would keep can't be read`, the backups were copied, but restic's answer about the offsite store wasn't in the form `mcsctl` expects. `mcsctl` then can't tell whether the host's store has lost backups, so it took nothing away from the offsite store, and didn't check it.

**Do:** Check that the store named is there and reachable, and the `offsite-store` and `offsite-store-id` settings. With no backup on the host, run `mcsctl backup` first.

When restic's answer can't be read, the next copy that is due tries again. If that one says the same, compare `restic version` on the Mac that makes the copies with the version `mcsctl` is tested with, in [tools/restic/go.mod](../../tools/restic/go.mod): another version may answer differently. Until it is put right, run `restic -r <offsite-store> --insecure-no-password check` yourself to look for damage.

### The copy has to wait

```text
one of the two stores is in use
is in use
the offsite store's disk has … GB free, and the copy needs … GB
```

**Means:** Another job holds a store, or the offsite disk has too little room.

**Do:** Nothing for a store in use: the next run tries again. For a full disk, free space on it.

### The host's store has lost backups

```text
nothing was taken away from the offsite store since the host's store has lost … of the backups that should still be in it
nothing was taken away from the offsite store since the host's store has lost backups, but protecting or checking the offsite store failed
```

**Means:** Backups that should still be in the host's store are gone from it. Nothing was taken away from the offsite store. With the first message, it still has all it had, and got what is new. With the second, something also went wrong with the offsite store, which may itself be damaged.

Both messages show only in the output of `mcsctl watch`, which for the hourly run is `~/Library/Application Support/mcsctl/watch.log`. `mcsctl status` and the join message don't show them. After the first message the copy counts as made, so no warning that it is too old follows either. To look for them, run this on the Mac that makes the copies. The log itself shows when one was written, since each run there starts with a line that has its date:

```sh
grep 'store has lost' ~/Library/Application\ Support/mcsctl/watch.log
```

**Do:** Find out what happened to the host's store before anything else. Each copy goes on like this until the lost backups are back, or are so old that the host would have trimmed them by now. From then on the copies trim them offsite too, so bring back whatever you want from them before that. Raising a count or the length of a protection can bring the warning on for a while with nothing lost. So can a backup job that failed or was refused, since `mcsctl` then can't tell when the host last trimmed its store: if nothing was lost, a good `mcsctl backup` clears it at the next copy.

With the second message, the end of it says what failed. Run `restic -r <offsite-store> --insecure-no-password check` to see whether the offsite store is damaged, and when it is, keep both stores as they are until you know what each still has.

### The copy is made, but the host doesn't show its date

```text
the offsite copy is made, but its date couldn't be left on
players on … see the new copy's date only after its next backup
```

**Means:** The copy is fine. What the host or the players see may be out of date.

**Do:** Nothing when the next backup or copy puts it right. Otherwise check the host and its exchange folder.

## mcsctl's config and API key

### There is no config, or it can't be read

```text
there is no config yet; write it with `mcsctl install`
the config in … can't be read, and has to be mended by hand
it isn't a JSON object
isn't a setting
, isn't JSON
, so take it out of the file by hand
is …, which isn't text: put it in double quotes
is a link that leads to no file; remove it, or point it at a file that is there
```

**Means:** `mcsctl` or `mcplay` couldn't read its config file.

**Do:** For `mcsctl`, run `mcsctl install` when there is none. Otherwise mend the file that the message names: the message gives the line, and the setting when it can. Mend that line, with the value in double quotes and a comma between settings. When the message says a key isn't a setting, take its line out of the file. For `mcsctl` that may be `pack`, `game-address` or `game-memory`, which `mcplay` keeps now: `mcplay config set <key> <value>` sets them there.

### A setting of mcsctl or mcplay is wrong

```text
the config needs putting right, with `mcsctl config set <key> <value>` or in
the config needs putting right, with `mcplay config set <key> <value>` or in
is empty
is …, which starts or ends with a space, or has a line break or control character
is …, which isn't an ssh name: it can't have a space or start with -
is …, which isn't a stack's name: use small letters, digits, - and _, with a letter or digit first
is …, which isn't a full path on the host: start it with /
is …, which isn't a port: use a number from 1 to 65535
is …, which isn't a full path: start it with /
is …, which isn't a path inside the infra repo's clone
is …, which isn't a .yaml or .yml file
has …, which isn't a licence's ID: write them like MIT,Apache-2.0
is …, which is neither a folder's full path nor a restic location with its kind first, like sftp
is …, which isn't a length of time: write it like 1d or 36h
is …: use 1h to 30d
is …, which isn't a pack's name: use a name with no / in it, no space at either end, and no - or . at its start
pack is …, which can't be a pack's name, because mcplay has a command of that name: use another name
is …, which isn't a server's address: write it like play.example.com, 192.0.2.7:25565 or [2001:db8::7]:25565
is …, which isn't an amount of memory: write it like 6G or 6144M
is …: use 1G to 64G
```

**Means:** The setting named before these words is wrong.

**Do:** Set it with `mcsctl config set <key> <value>`, or with `mcplay config set <key> <value>` when it is a setting of `mcplay`.

### mcsctl install didn't finish

```text
nothing was written
nothing was written; give each setting as a flag, such as --ssh-name <name>
the config is written, but the hourly watch isn't set up; run mcsctl install again once this is put right
```

**Means:** The message says whether the config was written.

**Do:** Put the cause right and run `mcsctl install` again.

### The API key is missing or wrong

```text
there is no key for Doco-CD's API yet: put one with the write role in
should hold the key for Doco-CD's API, and nothing else
```

**Means:** `mcsctl` needs a Doco-CD API key in the named file.

**Do:** Put a key with the write role in that file, with nothing else in it.

## The hourly watch

### The hourly watch can't be set up

```text
the hourly job's file can't be written
the hourly job can't be loaded
the hourly job can't be loaded: launchctl bootstrap failed with exit code
```

**Means:** This Mac didn't take the job that runs `mcsctl watch` each hour.

**Do:** Put right what the message says, such as a folder's permissions, and run `mcsctl install` again.

### The watch couldn't keep its records

```text
the last report, in …, can't be read
the report wasn't kept for next time
the log couldn't be cut down
the update wasn't kept for status to tell of
the last update, in …, can't be read
```

**Means:** `mcsctl` couldn't read or write its own records or log.

**Do:** Check the permissions and free disk of the folder named. A report is kept again at the next good run. An update that wasn't kept, or can't be read, is in place all the same: only `mcsctl status` doesn't tell of it, and `mcsctl --version` shows the version. A damaged file of the last update makes `mcsctl status` warn at every run until the next update writes it again. Deleting the file the message names stops that, and loses only what `mcsctl status` tells of the last update.

## Updating mcplay and mcsctl

### The program couldn't be updated

```text
not updated, so … is as it was
this … (…) was built from the code by hand, so it isn't updated. To get the released one, paste this line into a terminal
curl -fsSL …/install-….sh | sh
can't tell which file is running
couldn't look for the newest release
there is no release yet
… answered …, not with where the newest release is
… didn't say which release is the newest
couldn't reach
… didn't answer in time
couldn't download the checksums of release
release … doesn't have one checksum for
couldn't download … of release
the download stopped partway
… answered with too much
the download of … doesn't match the release's checksum
couldn't put the new … in place
couldn't look for a new version of mcplay, so this start goes on with …
the new mcplay couldn't be started, so this start goes on with …
```

**Means:** `mcplay update`, `mcsctl update`, the hourly job's update of `mcsctl` or a start of a game with `mcplay` changed nothing, and the program is as it was. A start of a game updates `mcplay` first: it says that it is downloading the new version, and when the look or the update fails it goes on with the version that is there. When the new version is in place and only couldn't be started, this start goes on with the old one and the next start is the new one. Either this copy was built from the code by hand, which isn't updated, or the newest release couldn't be found, downloaded, checked or put in place. The words after the last colon say why. A start that couldn't look for a new version doesn't say why, and `mcplay update` does.

**Do:** For a copy built by hand, paste the install line from the message to get the released one. For a network or download failure, try again later. When the program couldn't be put in place, make its folder writable. To update again, run `mcplay update` or `mcsctl update`, whichever failed. The hourly job says this in `watch.log`, as a warning, does its other work, and tries again at its next run. A start of a game needs nothing done first: play, and the next start tries again. A start gives the download 30 seconds, and `mcplay update` allows a slow one more time.
