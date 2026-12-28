# Make a release

Use this to move the server to another Minecraft version, or to change its mods.

## Upgrade

Run this, check the changes that it shows, and answer `y`:

```sh
mcsctl release <minecraft-version>
```

To update only the mods and Fabric, give the version that runs now, which is `VERSION`
in the compose file.

When it says that the release is done, join and look round the world before everybody
plays on. If something is wrong, an [undo](undo.md) loses the least now.

## Add or remove a mod

1. Run `git pull` in the infra repo's clone. Then edit `MODRINTH_PROJECTS` in the
   compose file. Write a new mod as its name on Modrinth, with no version. When you
   remove a mod, also remove the ones that only it needed.
2. Commit the edit, but don't push it. A push would change the running game without a
   backup. `mcsctl` pushes it once the game is to stop.
3. If you removed a mod, check that with `git show`. The release doesn't list it among its
   changes, and what the mod added to the world can go with it.
4. Release the version that runs now, as above.

## Take a mod edit back

Do this when you give up on a release that you edited the mods for. The server may be running
with the edit already, and the next release would carry it along. If the game is still held, do
this before you [lift the hold](stuck-hold.md#lift-a-releases-hold-by-hand).

Run `git pull`, find your commit with `git log`, then:

```sh
git revert --no-edit <commit-ID>
git push
```

Name your own commit rather than `HEAD`, which may be one of `mcsctl`'s.
