# Restore a backup

Use this to put back the world from a backup of your choice, without changing the
release.

**What was played since that backup is only in the folder you set aside.**

The placeholders:

- `<ssh-name>`: the name ssh reaches the host by.
- `<store-folder>`: the folder on the host that the backup job mounts at
  `/backups`.
- `<world-folder>`: the folder on the host that it mounts at `/data`.
- `<LEVEL>`: the world's folder in it, `LEVEL` in the compose file.
- `<guard-image>`: the backup job's `image` in the compose file, in full.
- `<store-id>` and `<min-free-disk>`: the backup job's `MCS_STORE_ID` and
  `MCS_MIN_FREE_DISK`.
- `<infra-clone>` and `<compose-file>`: your clone of the infra repo,
  and the game's compose file in it.

For anything that goes wrong, see [troubleshooting](troubleshooting.md).

## Restore it beside the world

This can run while people play.

1. From your Mac, list the backups:

   ```sh
   restic -r sftp:<ssh-name>:<store-folder> --insecure-no-password snapshots
   ```

   You should see each backup's ID, time and tags. Pick one. Don't pick one whose
   `version` tag is a newer Minecraft than the one that runs now.

2. On the host, with a login that may use Docker, run:

   ```sh
   docker run --rm \
     -e MCS_STORE_ID=<store-id> \
     -e MCS_MIN_FREE_DISK=<min-free-disk> \
     -e LEVEL=<LEVEL> \
     -v <world-folder>:/data \
     -v <store-folder>:/backups \
     <guard-image> restore <backup-ID>
   ```

   `<backup-ID>` is the ID from step 1. You should see "The backup is in the
   folder <LEVEL>-restored-<first 8 of the ID>, beside the world." The folder is
   safe to use only once you have seen that.

   If the restore was cut off before then, the folder may be there with only part
   of the backup in it. On the host, check that `docker ps` shows no
   `mcs-guard restore` still running, delete the folder, and run the restore
   again:

   ```sh
   sudo rm -r <world-folder>/<LEVEL>-restored-<first 8 of the ID>
   ```

   Type the whole name: `<world-folder>/<LEVEL>` alone is the live world.

## Swap it in

1. In `<compose-file>`, set the game's `replicas` to 0 to hold it. Then commit and
   push:

   ```sh
   git -C <infra-clone> commit -m "Hold the game to restore a backup" <compose-file>
   git -C <infra-clone> push
   ```

   If the push is refused because the clone is behind, run `git pull` first.

2. Wait until `mcsctl status` shows the game down. It calls this hold an
   unfinished release: that is expected.
3. On the host, set the world aside and put the restored folder in its place:

   ```sh
   sudo mv <world-folder>/<LEVEL> <world-folder>/<LEVEL>-aside
   sudo mv <world-folder>/<LEVEL>-restored-<first 8 of the ID> <world-folder>/<LEVEL>
   ```

   You should see no output. `sudo ls <world-folder>` shows both folders.

4. Set `replicas` back to 1, then commit and push:

   ```sh
   git -C <infra-clone> commit -m "Start the game on the restored world" <compose-file>
   git -C <infra-clone> push
   ```

5. Run `mcsctl status` until you see the game up, and join to check the world.
6. Make a backup of the restored world:

   ```sh
   mcsctl backup
   ```

   You should see "The backup was made at <time>."

Delete `<world-folder>/<LEVEL>-aside` by hand once you are sure you don't need it.
