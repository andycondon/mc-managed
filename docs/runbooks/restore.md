# Restore a backup

Use this to put back the world from a backup of your choice, and keep the release that
runs now. What was played since that backup is then only in the world that you set aside.

[Names in the commands](README.md#names-in-the-commands) says where to find the values.

## If the world is missing

When a message says that the world may be missing or damaged, first stop the game from
making a new one: do step 3 now, unless the game is held already. Then look for the world, by
step 1 of [look at the world first](stuck-hold.md#look-at-the-world-first). If there is a
`<LEVEL>-before-undo-…` and no `<LEVEL>`, an undo is unfinished: see
[when an undo keeps failing](stuck-hold.md#when-an-undo-keeps-failing).

If you find the world, put it right and go to step 5. Otherwise restore a backup. If a release
holds the game, run that release again in place of step 5.

## Restore it

1. List the backups from your Mac, and pick one:

   ```sh
   restic -r sftp:<ssh-name>:<store-folder> --insecure-no-password snapshots
   ```

   **Don't pick one whose `version` is newer than the Minecraft that runs now.** Nothing
   stops the older game from opening that world, and it can damage it.

2. On the host, restore it into a folder beside the world. People can go on playing. Take
   the image, the store's ID and the free disk from the `backup` job in the compose file:

   ```sh
   sudo docker run --rm \
     -e MCS_STORE_ID=<store-ID> -e MCS_MIN_FREE_DISK=<min-free-disk> -e LEVEL=<LEVEL> \
     -v <world-folder>:/data -v <store-folder>:/backups \
     <mcs-guard-image> restore <backup-ID>
   ```

   Go on only when it says "The backup is in the folder …". Until then the folder may hold
   only part of the world. If the restore was cut off, see that `sudo docker ps` shows no
   restore still running. Then delete the folder and restore again. **Type its whole name, since
   `<LEVEL>` alone is the live world.**

   ```sh
   sudo rm -r <world-folder>/<LEVEL>-restored-<start-of-ID>
   ```

3. Hold the game: in the compose file, set its `replicas` to 0, then commit and push. Wait
   until `mcsctl status` shows the game down.

4. On the host, set the world aside and put the restored one in its place:

   ```sh
   cd <world-folder>
   sudo mv -T <LEVEL> <LEVEL>-aside
   sudo mv -T <LEVEL>-restored-<start-of-ID> <LEVEL>
   ```

   If there is no world to set aside, leave out the first `mv`.

5. **Check that `<LEVEL>` is there**, because the game makes a new world when it isn't. Then
   set `replicas` back to 1, commit and push.

6. When `mcsctl status` shows the game up, join and look at the world.

To go back to the world you had, hold the game again and swap the two folders. Once you are
sure that you don't need `<LEVEL>-aside`, delete it, and type its whole name then too.
