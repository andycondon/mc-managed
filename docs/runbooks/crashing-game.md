# A game that keeps crashing

Use this when the game crashes and starts again, or is still down after several minutes.

1. Find the cause in the game's log and its crash reports, often a mod's name:

   ```sh
   ssh <ssh-name> tail -n 200 <world-folder>/logs/latest.log
   ssh <ssh-name> ls -t <world-folder>/crash-reports
   ```

   If the game doesn't get far enough to write a log, look at what its container says:

   ```sh
   ssh -t <ssh-name> sudo docker compose -p <stack> logs --tail 200 minecraft
   ```

   [Names in the commands](README.md#names-in-the-commands) says where to find the values.

2. Choose a way out:

   - Wait until the mod has a fix, then go on with step 3.
   - Take the mod out. **What it added to the world can go with it, and step 3 makes no
     backup first.** Edit and commit as
     [add or remove a mod](release.md#add-or-remove-a-mod) says, but don't run the release
     there: go on with step 3 here.
   - [Undo the last release](undo.md), which loses what was played since. It works on a
     crashing game as it is, though it can first wait up to 15 minutes for the game to come
     up. Steps 3 and 4 aren't needed then.

3. Make a release that accepts that the game can't stop cleanly. Use the flag only for a
   game that won't stay up, because **after a crash it makes no backup of the world as it
   is now**. To keep the same Minecraft version, give `VERSION` from the compose file:

   ```sh
   mcsctl release <minecraft-version> --accept-cut-stop
   ```

   It can wait up to 15 minutes for the game to come up before it goes ahead. Let it wait.

4. Once the game is up, join and look at the places where people last played. A crash can
   leave the world half saved. If it is damaged, [restore a backup](restore.md).
