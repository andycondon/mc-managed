# A stuck hold

Use this when `mcsctl status` says that the game is held and no release or undo is going
on. **If a release said to look at the world or to put it back,
[do that first](#look-at-the-world-first).**

[Names in the commands](README.md#names-in-the-commands) says where to find the values.

## Finish what holds it

```sh
cd <infra-clone>
git pull
grep -E 'MCS_(UNDO_ID|NEXT_VERSION):' <compose-file>
git log -1 --format=%s --grep='^mcsctl.*: hold'
```

If either setting has a value, run the command in the last line again. If both are `""`,
somebody held it by hand, as for [restoring a backup](restore.md): finish those steps.

## Look at the world first

**Until a good world is in place, don't start the game and don't run the release again.**
The game would make a new world, or run on a damaged one: the release checks only that
`level.dat` can be read. Only a new server that you brought no world to has none to put back:
put right what kept its first release from running, and run it again.

1. Look for the world on the host:

   ```sh
   findmnt -T <world-folder>
   sudo ls -l <world-folder> <world-folder>/<LEVEL>
   journalctl -n 50 -t mcs-guard
   ```

   - `TARGET` isn't the mount point of the world's own disk: the disk isn't mounted.
   - At most `datapacks` and `session.lock` in the folder: the world is gone, or `LEVEL` is wrong.
   - "permission denied" in the log for a file in `/data`: a wrong owner, not a damaged world.
   - `level.dat` missing, empty or unreadable for another reason: a damaged world.

2. Mount the disk, correct `LEVEL`, or run `sudo chown -R 1000:1000 <world-folder>`. If the
   world is gone or damaged, put a backup in its place, by steps 1, 2 and 4 of
   [restore a backup](restore.md#restore-it).
3. Run the same release again, or [lift its hold](#lift-a-releases-hold-by-hand).

## When an undo keeps failing

**Never lift an undo's hold by hand.** The game could make a new world in place of a missing
one, or the newer release could convert the older world.

On the host, `journalctl -n 50 -t mcs-guard` shows why it fails. If it asks you to rename a
world's folder, use `sudo mv -T <old-name> <new-name>`, with `<world-folder>` for what it calls
`/data`, and **delete none of the folders**. Then run the same undo again.

## Lift a release's hold by hand

Do this when the release can't go ahead any more, with two exceptions:

- **When a release said to look at the world or to put it back,** first get
  [a good world in place](#look-at-the-world-first).
- **Until a server's first release is done, leave `replicas` at 0, whatever a message says.**
  With no version set, the game runs the newest Minecraft and converts the world to it.
  [The setup](setup-server.md#the-world-and-the-first-release) says how to go on.

1. In the compose file, set the game's `replicas` back to 1, and each `MCS_NEXT_` setting back
   to `""`. **If you edited the mods for this release, put `MODRINTH_PROJECTS` back in the same
   commit,** or the game starts on the edited mods. This shows its old value, in the `-` line
   under your commit:

   ```sh
   git -C <infra-clone> log -3 --oneline -L '/MODRINTH_PROJECTS:/,+1:<compose-file>'
   ```

   Commit and push.
2. Run `mcsctl status` until the game is up, which can take several minutes.
