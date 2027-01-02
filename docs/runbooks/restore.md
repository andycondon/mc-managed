# Restore a backup

Use this to put a backup's world back and keep the release that runs now. What was played
since the newest backup is then only in the world that you set aside.

[Names in the commands](README.md#names-in-the-commands) says where to find the values.

## If the world is missing

When a message says that the world may be missing or damaged, **first hold the game by step 3,**
so that it can't make a new one. Then [look for the world](stuck-hold.md#look-at-the-world-first),
by step 1 there. If there is a `<LEVEL>-before-undo-…` and no `<LEVEL>`,
[finish the undo](stuck-hold.md#when-an-undo-keeps-failing) instead.

If you find the world, make the check in step 4, put the world right and go to step 5.
Otherwise restore a backup. If a release holds the game, run it again in place of step 5.

## Restore it

1. List the backups from your Mac, and pick one:

   ```sh
   restic -r sftp:<ssh-name>:<store-folder> --insecure-no-password snapshots
   ```

   **Don't pick one whose `version` is newer than the Minecraft that runs now.** Nothing
   stops the older game from opening that world, and it can damage it.

2. On the host, restore it beside the world, while people play on. The values are in the
   `backup` job in the compose file:

   ```sh
   sudo docker run --rm \
     -e MCS_STORE_ID=<store-ID> -e MCS_MIN_FREE_DISK=<min-free-disk> -e LEVEL=<LEVEL> \
     -v <world-folder>:/data -v <store-folder>:/backups \
     <mcs-guard-image> restore <backup-ID>
   ```

   **Go on only when it says "The backup is in the folder …".** Until then it may hold
   only part of the world. If the restore was cut off, **wait until `sudo docker ps` shows no
   `mcs-guard restore`,** then delete the folder and restore again. **Type its whole name, since
   `<LEVEL>` alone is the live world.**

   ```sh
   sudo rm -r <world-folder>/<LEVEL>-restored-<start-of-ID>
   ```

3. Hold the game: set its `replicas` to 0 in the compose file, commit and push.

4. On the host, run `sudo docker ps`. **Move no folder while it shows a name that starts with
   `<stack>-`,** since the game or a job could still be using it. Then swap the worlds:

   ```sh
   cd <world-folder>
   sudo mv -T <LEVEL> <LEVEL>-aside
   sudo mv -T <LEVEL>-restored-<start-of-ID> <LEVEL>
   ```

   With no world to set aside, leave out the first `mv`. You can now
   [keep the faraway view](#keep-the-faraway-view).

5. **Check that the world is there**, because the game makes a new one when it isn't:

   ```sh
   sudo ls -l <world-folder>/<LEVEL>/level.dat
   ```

   Then set `replicas` back to 1, commit and push.

6. When `mcsctl status` shows the game up, join and look at the world.

## Keep the faraway view

Distant Horizons keeps the land it draws far away in files of its own, inside the world. When
`MCS_SKIP_PATHS` in the compose file leaves them out of the backups, a restored world starts
with an empty view, which fills in again as people play. Buildings and belongings aren't in
these files, so you can leave it at that.

To keep the view, move the files over from the world that was set aside. **Do this only when
both worlds are from the same Minecraft version.** It hasn't been tried with an older Distant
Horizons than the one that last used the files. Those files are newer than the ones in a
backup. When that world is gone, damaged or has none, use
[the terrain backup](#from-the-terrain-backup) instead.

With the game held and the check in step 4 made, run this on the host. `<set-aside>` is the
folder of the world that was set aside, such as `<LEVEL>-aside`:

```sh
cd <world-folder>
sudo find <LEVEL> -name 'DistantHorizons.sqlite*' -delete
sudo find <set-aside> -name 'DistantHorizons.sqlite*' -printf '%P\0' |
  sudo xargs -0 -I{} mv <set-aside>/{} <LEVEL>/{}
```

Then go on from step 5.

### From the terrain backup

The `backup-terrain` job keeps one backup of the faraway view, in a store of its own. **Put it
back before the next monthly run.** That run replaces the only copy, on the host and then
offsite, with one of the view that has started again.

Hold the game by step 3 and **make the check in step 4** first. If the host's terrain store is
gone or damaged, [bring it back](backup-store.md#bring-the-terrains-store-back).

1. From your Mac, find the terrain backup's ID and its `version`, which is its Minecraft
   version. Compare that with the `version` of the backup that the world came from:

   ```sh
   restic -r sftp:<ssh-name>:<terrain-store-folder> --insecure-no-password snapshots
   restic -r sftp:<ssh-name>:<store-folder> --insecure-no-password snapshots
   ```

   With another version, the files may not fit, and the view may have to start again.

2. On the host, restore it beside the world. It needs room for the terrain on the world's
   disk, and `<min-free-disk>` has to stay free on top of that:

   ```sh
   sudo docker run --rm \
     -e MCS_STORE_ID=<terrain-store-ID> -e MCS_MIN_FREE_DISK=<min-free-disk> -e LEVEL=<LEVEL> \
     -v <world-folder>:/data -v <terrain-store-folder>:/backups \
     <mcs-guard-image> restore <terrain-backup-ID>
   ```

   **Go on only when it says "The backup is in the folder …".** If the restore was cut off,
   delete the folder and restore again, as in step 2 of [restore it](#restore-it). In the
   commands below, `<start-of-ID>` is that of the terrain backup.

3. Check that the world and the backup's files are there. **Go on only when `ls` shows
   `level.dat` and `find` lists files:**

   ```sh
   cd <world-folder>
   sudo ls -l <LEVEL>/level.dat
   sudo find <LEVEL>-restored-<start-of-ID> -name 'DistantHorizons.sqlite*'
   ```

4. Take out the terrain files that the world has by now, and move the backup's to the same
   places. The files are moved as user 1000, who runs the game and has to own them and any
   folder made for them:

   ```sh
   sudo find <LEVEL>-restored-<start-of-ID> -name 'DistantHorizons.sqlite*' | grep -q . &&
     sudo find <LEVEL> -name 'DistantHorizons.sqlite*' -delete
   sudo find <LEVEL>-restored-<start-of-ID> -name 'DistantHorizons.sqlite*' -printf '%P\0' |
     sudo setpriv --reuid=1000 --regid=1000 --clear-groups \
       xargs -0 -I{} sh -c 'mkdir -p "$(dirname "$2")" && mv -T "$1" "$2"' sh \
         <LEVEL>-restored-<start-of-ID>/{} <LEVEL>/{}
   ```

   **If the move stops partway, run only the second command again.** The first one would
   delete the files that have been moved.

5. Delete the folder that is left. First check that it has no file:

   ```sh
   sudo find <world-folder>/<LEVEL>-restored-<start-of-ID> -type f
   ```

   Go on only when `find` lists nothing and gives no error. Then delete the folder. **Type its
   whole name, since `<LEVEL>` alone is the live world.**

   ```sh
   sudo rm -r <world-folder>/<LEVEL>-restored-<start-of-ID>
   ```

   Then go on from step 5 of [restore it](#restore-it), which starts the game.

## Go back to the world you had

Hold the game by step 3, **make the check in step 4,** swap the folders, and go on from step 5:

```sh
cd <world-folder>
sudo mv -T <LEVEL> <LEVEL>-restored-<start-of-ID>
sudo mv -T <LEVEL>-aside <LEVEL>
```

## Delete the world you set aside

Do this once you are sure that you don't need it. **Type the whole name, since `<LEVEL>` alone
is the live world.**

```sh
sudo rm -r <world-folder>/<LEVEL>-aside
```
