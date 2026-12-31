# A lost host

Use this to rebuild the server on a new host when the old one is gone. You need the infra
repo, the age keys from the password manager and the offsite store.

What was played since the newest offsite backup is lost. So is anything outside the
world's own folder, such as the mods' config files, because backups don't have it. If the
backups leave out Distant Horizons' files, the restored world has no faraway view. Step 6 puts
it back from the terrain backup. Without one, it fills in again as people play.

1. **Hold the game first**, or it starts on a new, empty world. In the compose file, set
   the game's `replicas` to 0, then commit and push.
2. Make `<ssh-name>` reach the new host. Set up [the host](setup-server.md#the-host) and
   [Doco-CD](setup-server.md#doco-cd) as for a new server. Give it the old host's age key,
   which opens the secrets that the repo has already.
3. [Bring the backup store back](backup-store.md#bring-it-back-from-the-offsite-store). With a
   terrain backup, [bring the terrain's store back](backup-store.md#bring-the-terrains-store-back)
   too.
4. [Restore the newest backup](restore.md#restore-it), by steps 1, 2 and 4 there. Note its
   `release` tag.
5. **Compare that tag with `MCS_RELEASE` in the compose file.** If they differ, the game
   would start with other versions than the world was played on, which can damage it. In that
   case find the commit of the tag's release:

   ```sh
   git -C <infra-clone> log -G'MCS_RELEASE:.*<release>' --oneline -- <compose-file>
   ```

   The last line is the commit that made it. Put back what the compose file had there for
   the game's `image`, `MCS_RELEASE`, `VERSION`, `MCS_DATA_VERSION`, the two `FABRIC_`
   settings and `MODRINTH_PROJECTS`. Put back the second line of `MOTD` too, the one with
   the versions, because `mcplay` picks the players' mods by it.
6. With a terrain backup, and backups that leave out Distant Horizons' files, put the faraway
   view back, by [From the terrain backup](restore.md#from-the-terrain-backup). The game is
   held already. **Do it before the next monthly run**, and come back here after its last
   step, without going on to start the game there.
7. **Check on the host that the world is there**, because the game makes a new one when it
   isn't:

   ```sh
   sudo ls -l <world-folder>/<LEVEL>/level.dat
   ```

   Then set `replicas` to 1, and any `MCS_NEXT_` or `MCS_UNDO_` setting that isn't empty to
   `""`. Commit and push.
8. When `mcsctl status` shows the game up, join and look at the world.
