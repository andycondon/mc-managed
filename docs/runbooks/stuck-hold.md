# A stuck hold

Use this when `mcsctl status` says that the game is held and no release or undo is going
on, or when a release says to look at the world or to put it back.

[Names in the commands](README.md#names-in-the-commands) says where to find the values.

## Finish what holds it

If a release said to look at the world or to put it back, [do that first](#look-at-the-world-first).
Otherwise find the command in the last commits of the infra repo, and run it again:

```sh
git -C <infra-clone> pull
git -C <infra-clone> log -5 --format=%s
```

The line to look for is like "mcsctl release 26.4.1: hold the game for …". The command
carries on, and ends with the game up or says why it can't.

## Look at the world first

The world is missing or can't be read. **Until a good world is in place, don't start the game
and don't run the release again.** The game would make a new world, or play on a damaged one.
For as long as the world is missing or its `level.dat` can't be read, the release keeps the
game held, whatever else it is refused for. But it sees no other damage: once `level.dat` can
be read, a release that is refused for another reason lifts the hold.

1. Look for the world on the host:

   ```sh
   findmnt -T <world-folder>
   sudo ls -l <world-folder> <world-folder>/<LEVEL>
   journalctl -n 50 -t mcs-guard
   ```

   The disk may not be mounted, `LEVEL` in the compose file may name another folder, or
   `level.dat` may be missing or empty. Put right what you find.

2. If the world is gone or damaged, put a backup in its place, by steps 1, 2 and 4 of
   [restore a backup](restore.md#restore-it). Leave `replicas` at 0.
3. Run the same release again. If you don't want it any more,
   [lift its hold](#lift-a-releases-hold-by-hand).

If the game never came up after the server's first release, there has never been a world to
put back. Then set `MCS_RELEASE` in the compose file back to `""`, commit and push, and run
the release again. **Never do this on a server that has had a world**, because the game would
make a new one in its place. If it is the first release itself that left no record, put right
what kept its job from running, and run it again.

## When an undo keeps failing

**Never lift an undo's hold by hand.** The world may be missing at that moment, and the
game would make a new one in its place. Or it may be the older world already, which the
newer release would convert.

Read why it fails, on the host:

```sh
journalctl -n 50 -t mcs-guard
```

The log may ask you to rename a world's folder. What it calls `/data` is the folder on the
host that the compose file mounts there. Rename as it says, delete none of the folders,
and run the same undo again.

## Lift a release's hold by hand

Do this when the release can't go ahead any more, for example because a mod has no version
for it. The release hasn't touched the world, so the current one can start on it. There are two exceptions:

- **When a release said to look at the world or to put it back,** first get
  [a good world in place](#look-at-the-world-first).
- **On a server's first release,** leave `replicas` at 0. There is no earlier release to come
  back, and [the setup](setup-server.md#the-world-and-the-first-release) says how to go on.

1. If you edited the mods for this release, [take the edit back](release.md#take-a-mod-edit-back)
   first. Otherwise the game starts on the edited mods.
2. In the compose file, set the game's `replicas` back to 1, and each `MCS_NEXT_` setting back
   to `""`. Commit and push.
3. Run `mcsctl status` until the game is up, which can take several minutes.

If no command is named in the commits, somebody held the game by hand, as for
[restoring a backup](restore.md). Finish that first, and then lift the hold in the same
way.
