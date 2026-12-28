# Make a release

Use this to move the server to another Minecraft version, or to change its mods. A new
version converts the world, and the only way back is an [undo](undo.md), which loses what was
played since.

[Names in the commands](README.md#names-in-the-commands) says where to find the values.

## Upgrade

1. For a new Minecraft version, first [make a set](client-packs.md) for each pack and send it
   to everybody who plays it with `mcplay`, since they can't join without one. Tell players who
   look after their own mods to change their Minecraft version once the release is done.
2. Release the version. To update only the mods and Fabric, give the one that runs now, which
   is `VERSION` in the compose file.

   ```sh
   mcsctl release <minecraft-version>
   ```

3. Before everybody plays on, join and look round the world, also for what the mods keep in it.
   Nothing warns when some of that is missing, and an undo loses the least now.

## Add or remove a mod

1. Run `git -C <infra-clone> pull`, then edit `MODRINTH_PROJECTS` in the compose file:
   - **To add a mod,** write its name on Modrinth, with no version.
   - **To remove one,** take it out, and the mods that only it needed. **What a removed mod added
     to the world can go with it.**
2. Commit the edit, but **don't push it**. A push would change the running game without a
   backup. The release pushes it.
3. If you removed a mod, check that with `git -C <infra-clone> show`, since the release doesn't
   list it.
4. Release the version that runs now, and look round the world as after an upgrade:

   ```sh
   mcsctl release <minecraft-version>
   ```

## Take a mod edit back

Do this when you give up on a release that you edited the mods for, since the server may be
running with the edit already, and the next release would carry it along. If the game is still
held, do this before you [lift the hold](stuck-hold.md#lift-a-releases-hold-by-hand).

1. Find the commit with your edit:

   ```sh
   git -C <infra-clone> pull
   git -C <infra-clone> log -20 --oneline
   ```

2. Revert that commit by its ID, and push. **Don't use `HEAD`**, which may be one of
   `mcsctl`'s: that could hold the game again, or start it with your edit.

   ```sh
   git -C <infra-clone> revert --no-edit <your-commit-ID>
   git -C <infra-clone> push
   ```
