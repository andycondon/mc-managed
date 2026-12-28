# A stuck hold

Use this when the game is held, so it stays down, after a release or an undo.

`<infra-clone>` is your clone of the infra repo, and `<compose-file>` is
the game's compose file in it. `<world-folder>` is the folder on the host that the
backup job mounts at `/data`, and `<LEVEL>` is the world's folder in it, `LEVEL` in
the compose file. For anything else, see [troubleshooting](troubleshooting.md).

## Finish it

1. See that the game is held:

   ```sh
   mcsctl status
   ```

   You should see "the game is held".

2. Find the command that has it held, in the message of the hold's commit:

   ```sh
   git -C <infra-clone> pull
   git -C <infra-clone> log -5 --format=%s
   ```

   You should see a line such as
   "mcsctl release <minecraft-version>: hold the game for <id>".

3. If a release said to look at the world, or to put it back, before the game
   starts, first [look at the world](#look-at-the-world-first).
4. Run that same command again. You should see it carry on and end with the game
   up, or say why it can't.

## Look at the world first

A release says to do this when:

- it can't tell which Minecraft saved the world
- there is no world, on a server that has had a release
- it left no record, and there is no world or it can't be read

The game stays held. It says to look at the world, to put it back, or either.
Don't start the game, and don't run the release again, until the world is back and
right. A game that starts without a world makes a new one in its place.

One exception is [a server that has never had a world](#a-server-that-has-never-had-a-world).

Do this on the host.

1. Look for the old world. See that the world's disk is mounted:

   ```sh
   findmnt -T <world-folder>
   ```

   You should see the disk you keep the world on.

2. See that `LEVEL` in `<compose-file>` names the world's folder:

   ```sh
   sudo ls <world-folder>
   ```

   You should see a folder with the name that `LEVEL` gives.

3. List the world's files:

   ```sh
   sudo ls -l <world-folder>/<LEVEL>
   ```

   You should see the world's files, with `level.dat` among them, not empty. When
   there is no world, the folder isn't there, or is empty, or holds only
   `datapacks` and `session.lock`.

4. Read what the refusal names:

   ```sh
   journalctl -n 50 -t mcs-guard
   ```

   You should see "it can't tell which Minecraft saved the world", and after it
   what is wrong. Or you see "there is no world in …, and the server has had a
   release, so there should be one". After a release that left no record, you may
   see neither.

5. Put right what you found, such as a disk that isn't mounted, or a wrong `LEVEL`.
   If the world is damaged, or really gone, put a good one in its place from a
   backup, as [restore](restore.md) says, with these changes:

   - Skip step 1 of "Swap it in": the game is held already.
   - If there is no `<world-folder>/<LEVEL>` folder, there is nothing to set aside.
     In step 3, leave out the first command.
   - Stop after step 3. Leave step 4, which sets `replicas` back to 1, and what
     follows it.

6. Run the same release again, as in step 4 of [Finish it](#finish-it). Do this
   only once the world is back and right: a release that refuses for another reason
   lifts the hold, and the game starts on the world.

If you don't want the release any more,
[lift the hold by hand](#lift-the-hold-by-hand), but only once a good world is in
place.

### A server that has never had a world

This is so when the game never came up after its first release. There is no world
to put back. **Never do this on a server that has had a world**: the game would
make a new one in its place.

1. Get the latest infra repo:

   ```sh
   git -C <infra-clone> pull
   ```

   You should see it end without a conflict.

2. In `<compose-file>`, set `MCS_RELEASE` back to `""`. You should see only that
   line in `git -C <infra-clone> diff`.
3. Commit and push:

   ```sh
   git -C <infra-clone> commit -m "Make the next release the first one" <compose-file>
   git -C <infra-clone> push
   ```

   You should see the commit made and the push succeed.
4. Run the same release again. It is now a first release. You should see it end
   with the game up.

A new server's first release that left no record needs none of this. Put right what
kept the job from running, and run the release again.

## Lift the hold by hand

Do this only for a release that can't be finished, or for an undo that `mcsctl`
said was refused.

**After a release that said to look at the world, or to put it back,**
[look at the world first](#look-at-the-world-first). Lift the hold only once a good
world is in place.

**Never lift it by hand after an undo when `mcsctl` said that:**

- it failed part way
- its result isn't known
- it didn't start again
- it "is done, but it couldn't be committed"
- "An earlier undo has already changed the world"

The same goes for a refused undo when an earlier run of it ended in one of these
ways. The world may be missing, and the game would make a new one. Or it may be the
older release's world, and the newer release would start on it.

Instead, run the same undo again. If the message says to, run `git pull` in the clone
first.

1. In `<compose-file>`, set the game's `replicas` back to 1. You should see only
   that line in `git -C <infra-clone> diff`.
2. Commit and push. The commit runs the infra repo's `make check` first:

   ```sh
   git -C <infra-clone> commit -m "Lift the hold by hand" <compose-file>
   git -C <infra-clone> push
   ```

   You should see the commit made and the push succeed.
3. Run `mcsctl status` until you see the game up. This can take several minutes.
