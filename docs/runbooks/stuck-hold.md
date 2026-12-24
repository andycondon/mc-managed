# A stuck hold

Use this when the game is held, so it stays down, after a release or an undo.

`<infra-clone>` is your clone of the infra repo, and `<compose-file>` is
the game's compose file in it. For anything else, see
[troubleshooting](troubleshooting.md).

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

3. Run that same command again. You should see it carry on and end with the game
   up, or say why it can't.

## Lift the hold by hand

Do this only for a release that can't be finished, or for an undo that `mcsctl`
said was refused.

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
