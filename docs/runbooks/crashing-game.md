# A game that keeps crashing

Use this when the game crashes and starts again, or won't come up. A game that is only
starting is also reported as down, so give it a few minutes first.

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

   - Wait until the mod has a fix.
   - [Take the mod out](release.md#add-or-remove-a-mod). What it added to the world can
     go with it.
   - [Undo the last release](undo.md), which loses what was played since.

3. For a fix or a mod taken out, make a release that accepts that the game can't stop
   cleanly. For the same Minecraft version, give `VERSION` from the compose file:

   ```sh
   mcsctl release <minecraft-version> --accept-cut-stop
   ```

   It first waits up to 15 minutes for the game to come up, which a crashing one may never do.
   Let it wait.

   **After a crash it makes no backup of the world as it is now**, so use the flag only
   for a game that won't stay up.

4. Once the game is up, join and look at the places where people last played. A crash can
   leave the world half saved. If it is damaged, [restore a backup](restore.md).
