# A lost host

Use this to rebuild the server on a new host when the old one is gone.

You need the infra repo, the age keys from the password manager and the offsite
store.

**What is lost: play since the newest offsite backup, and whatever is outside
the world's folder, such as mods' config files. Backups hold only that folder.**

The placeholders are those of [setup](setup-server.md): `<ssh-name>`, `<store-folder>`,
`<world-folder>`, `<LEVEL>`, `<offsite-store>`, `<infra-clone>` and
`<compose-file>`.

If a release or an undo was unfinished when the host was lost, first read the
warning in [stuck hold](stuck-hold.md).

For anything that goes wrong, see [troubleshooting](troubleshooting.md).

## Hold the game first

Without this, Doco-CD would start the game on a new, empty world.

1. In `<compose-file>`, set the game's `replicas` to 0. Then commit and push:

   ```sh
   git -C <infra-clone> commit -m "Hold the game: the host is lost" <compose-file>
   git -C <infra-clone> push
   ```

   You should see the commit pushed.

## The new host and its store

1. Make `<ssh-name>` reach the new host. Then set up
   [the host](setup-server.md#the-host) and [Doco-CD](setup-server.md#doco-cd) as in setup,
   with the host's old age key.
2. From your Mac, make the new host store with the offsite store's chunker
   settings:

   ```sh
   restic init --insecure-no-password -r sftp:<ssh-name>:<store-folder> \
     --from-repo <offsite-store> \
     --from-insecure-no-password --copy-chunker-params
   ```

   You should see that a repository was created.

3. Copy every backup into it (`restic copy`), from your Mac:

   ```sh
   restic -r sftp:<ssh-name>:<store-folder> --insecure-no-password copy \
     --from-repo <offsite-store> --from-insecure-no-password
   ```

   You should see each backup saved.

4. On the host, give the files to user 1000:

   ```sh
   sudo chown -R 1000:1000 <store-folder>
   ```

   You should see no output. The login `mcsctl` uses must still be able to read
   and write the store.

5. Read the new store's ID:

   ```sh
   restic -r sftp:<ssh-name>:<store-folder> --insecure-no-password cat config
   ```

   Set `MCS_STORE_ID` in `<compose-file>` to its `id`. Then commit and push:

   ```sh
   git -C <infra-clone> commit -m "Use the new host's backup store" <compose-file>
   git -C <infra-clone> push
   ```

   Within a few minutes, Doco-CD's log should show that it deployed the project.

## Put the world back

1. Restore the newest backup, as
   [restore](restore.md#restore-it-beside-the-world) says. Note its `release`
   tag.
2. On the host, rename the restored folder to the world's name:

   ```sh
   sudo mv <world-folder>/<LEVEL>-restored-<first 8 of the ID> <world-folder>/<LEVEL>
   ```

   You should see no output.

3. Check that the backup's `release` tag is the `MCS_RELEASE` in
   `<compose-file>`. If it isn't, the last release came after the newest offsite
   backup: keep `replicas` at 0, and put the release's pins and the game's image
   back to what the infra repo's history has for the release the tag names.
4. Set `replicas` to 1, then commit and push:

   ```sh
   git -C <infra-clone> commit -m "Start the game on the new host" <compose-file>
   git -C <infra-clone> push
   ```

5. Run `mcsctl status` until the game is up, and join to check the world.
