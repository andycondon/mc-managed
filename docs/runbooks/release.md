# Make a release

Use this to move to another Minecraft version, or to change the mods.

`<minecraft-version>` is a version such as 1.21.11. `<infra-clone>` is your
clone of the infra repo, and `<compose-file>` is the game's compose file
in it. For anything that goes wrong that isn't listed here, see
[troubleshooting](troubleshooting.md).

## Upgrade Minecraft

1. See how the server is:

   ```sh
   mcsctl status
   ```

   You should see the game up and nothing that needs attention.

2. Release the new version:

   ```sh
   mcsctl release <minecraft-version>
   ```

   You should see a table of what this release changes, then
   "Go ahead? The game stops for it. [y/N]". A warning about packs may show before
   the question: see ["Before a release"](client-packs.md#before-a-release).

3. Read the table and answer `y`. Any other answer changes nothing.
4. Wait. The players are warned, the game stops, a protected backup is made, and
   the game starts again. You should see "The release <release> is done, and the
   game is up."

## Change only the mods

Run the release above with the Minecraft version that runs now. It is `VERSION`
in `<compose-file>`. Each mod then moves to its newest stable version for it, and so does Fabric.

## The server's description

The release also writes the second line of the server's description, `MOTD` in
`<compose-file>`, in the same commit as the pins. That line gives the versions
that `mcplay` reads. Anything you wrote there or below it is replaced.

The first line is yours, and a release doesn't change it. Without a `MOTD` it is
empty. To change it, run `git pull` in `<infra-clone>`, edit what is before the
`\n` in `MOTD`, then commit and push.

## Add or remove a mod

1. In `<infra-clone>`, run `git pull`. You should see it end without a conflict.
2. In `<compose-file>`, edit `MODRINTH_PROJECTS`. It is one line, with commas
   between the mods. Add a new mod as its project alone, with no version. To
   remove a mod, delete its entry, and those of any mods that only it needed.
3. Commit, and don't push:

   ```sh
   git -C <infra-clone> commit -m "Change the mods" <compose-file>
   ```

   You should see the commit. `mcsctl` pushes it together with the hold.
4. Release the version that runs now with `mcsctl release <minecraft-version>`.
   An added mod has a row of its own in the table, under its project's name, from
   "none" to its version. A removed mod isn't in the table at all: to see the
   removal, run `git -C <infra-clone> show HEAD` before the release.
5. If the release doesn't go ahead and you won't run it again, take the edit
   back, so the next release doesn't carry it. First see which commits are last:

   ```sh
   git -C <infra-clone> log -5 --oneline
   ```

   - **The last commit is your "Change the mods"**: you answered no, or the
     release was refused before the hold. Nothing was pushed, so there is nothing
     to push now:

     ```sh
     git -C <infra-clone> revert --no-edit HEAD
     ```

   - **Above yours are mcsctl's "hold the game for" and
     "not done, so the current release comes back"**: your edit is pushed, and the
     server runs with the edited mods until you take it back. Revert your "Change
     the mods" by its commit ID, never `HEAD`, which would hold the game again.
     Then push:

     ```sh
     git -C <infra-clone> revert --no-edit <commit-ID>
     git -C <infra-clone> push
     ```

   - **The game is still held**: first finish or lift the hold, as in
     [a stuck hold](stuck-hold.md). Then look at the log again. If the release
     didn't finish, your edit is pushed, so take it back as in the case above.

## When a release is refused

`mcsctl` says why, and whether anything was changed.

| It says | What it means | What to do |
| --- | --- | --- |
| "has no stable version for Minecraft" | A mod, or one that it needs, isn't out for that version. | Wait for the mod, or remove it as above. |
| "which isn't in the allowed-licences setting" | A mod's licence isn't one you allow. | Leave the mod out, or allow its licence with `mcsctl config set allowed-licences <licences>`, giving the whole list. |
| "a newer Minecraft saved the world" | The version is older than the world. | Name a newer version. To go back, see [undo](undo.md). |
| "it can't tell which Minecraft saved the world" | The world's `level.dat` is missing or can't be understood. The game stays held. | Look at the world first. See [a stuck hold](stuck-hold.md#look-at-the-world-first). |
| "there is no world" | The server has had a release, and its world is missing. The game stays held. | Look for the old world first, such as on a disk that isn't mounted. Then run the same release again. See [a stuck hold](stuck-hold.md#look-at-the-world-first). |
| "the game's last stop was cut short" | The world may be only half saved. | See [a crashing game](crashing-game.md). |
| "Mojang lists no such release", "there is no such thing" or "there is no stable one" | The version is mistyped, or the server, its Java image or Fabric isn't out for it. | Check the version, or try again later. |
| "there isn't enough free disk" | The host's disk is too full. | Free room on the host. |
| "the backup store is missing" or "the backup store isn't the expected one" | The store's folder or disk isn't there, or it is another store. | Put the right store back. Don't make a new one in its place. |
| "`make check`" | The infra repo's own check refused the change. | Fix what it names in `<infra-clone>`. |
| "the infra repo has commits that its clone here doesn't" | The clone is behind. | Run `git pull` in the clone, then release again. |
| "is unfinished and has the game held" | An earlier release or undo didn't finish. | Run the command it names. See [a stuck hold](stuck-hold.md). |
| "mcsctl can't reach" | The host didn't answer. | Check that it is on and that `ssh <ssh-name>` works. |
