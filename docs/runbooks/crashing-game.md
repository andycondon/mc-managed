# A game that keeps crashing

Use this when the game crashes and starts again, or won't stay up.

`<ssh-name>` is the name ssh reaches the host by, `<game-container>` is the game's
container on it, and `<world-folder>` is the folder that the compose file mounts
at `/data`. For anything else, see [troubleshooting](troubleshooting.md).

1. See how the server is:

   ```sh
   mcsctl status
   ```

   You should see the game down or not answering, perhaps with a last stop that
   was cut short.

2. Find the cause in the game's log:

   ```sh
   ssh <ssh-name> tail -n 200 <world-folder>/logs/latest.log
   ssh <ssh-name> ls <world-folder>/crash-reports
   ```

   You should see the error the game ends with, often with a mod's name in it.

   With a login that may use Docker, which `<ssh-name>`'s need not be, you can
   also see the game's container and its output:

   ```sh
   ssh <ssh-name> docker ps -a
   ssh <ssh-name> docker logs --tail 200 <game-container>
   ```

3. Choose one:

   - Wait for the mod's fix, then release the version that runs now.
   - Take the mod out, as in [make a release](release.md), then release.
   - Go back to before the last release, as in [undo](undo.md). This loses what
     was played since.

4. For a fix or a mod taken out, release with:

   ```sh
   mcsctl release <minecraft-version> --accept-cut-stop
   ```

   `<minecraft-version>` is `VERSION` in the compose file, unless you are moving.
   The flag lets the release go ahead although the game's last stop was cut
   short.

5. Read what it says before you answer. **It takes no backup of the world as it
   is now.** It says which backup `mcsctl undo` would go back to, or that there is
   none or that it isn't known.
6. Answer `y`. Before the hold it waits up to 15 minutes for the game to be up,
   which a crashing game may never be. Then it goes on. You should see "The
   release <release> is done, and the game is up."
