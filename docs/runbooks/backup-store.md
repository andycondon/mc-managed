# The backup store is missing or damaged

Use this when a message says that a backup store is missing, isn't the expected one, is
damaged or has lost backups. The game can go on running meanwhile, but while the host's store
is missing or damaged, don't count on a new backup.

When the message is about the terrain's store, on the host or offsite, go to
[the terrain's store](#the-terrains-store). The other steps on this page are for the world's
stores.

[Names in the commands](README.md#names-in-the-commands) says where to find the values.

## It is missing, or isn't the expected one

**Don't make a new store before you have looked for the old one**, which has all your
backups.

1. Look in `<store-folder>` on the host. A store has a file called `config` and folders
   such as `data` and `snapshots`. If they aren't there, look for a disk that isn't
   mounted, or for a folder that was moved.
2. If there is a store, compare its `id` with `MCS_STORE_ID` in the compose file. When they
   differ, find the store that has the right one:

   ```sh
   restic -r <store-folder> --insecure-no-password cat config
   ```

3. If the store is gone for good, [bring it back](#bring-it-back-from-the-offsite-store).
4. Run `mcsctl backup`, which says when the backup was made.

For the offsite store, look in the same way at the place that `mcsctl config` shows. If it
is gone for good, make a new one as in [the backup stores](setup-server.md#the-backup-stores),
and give `mcsctl` its ID with `mcsctl config set offsite-store-id <ID>`.

## It is damaged

1. **On the Mac that makes the offsite copies, stop the hourly job first.** It changes the
   offsite store, which may have the only good backups. Without its file, it can't start again
   at your next login.

   ```sh
   launchctl bootout gui/$(id -u)/mcsctl.watch
   rm ~/Library/LaunchAgents/mcsctl.watch.plist
   ```

2. Check the store on the host, then the offsite store from your Mac. Without `--read-data`,
   `restic check` misses damage inside the backups. With it, a remote store can take long:

   ```sh
   restic -r <store-folder> --insecure-no-password check --read-data
   restic -r <offsite-store> --insecure-no-password check --read-data
   ```

   If neither has errors, the [jobs' log](README.md#when-something-fails) says what else went
   wrong, and you can go to step 5.

   If only the offsite store is damaged, move it aside. Don't delete it, since it may have
   backups that the host's store has lost. Make a new one as in
   [the backup stores](setup-server.md#the-backup-stores), give `mcsctl` its ID with
   `mcsctl config set offsite-store-id <ID>`, and go to step 5.

   If both are damaged, change nothing in either. Hold the game, as in step 3 of
   [restore a backup](restore.md#restore-it), **make the check in step 4 there,** and only then
   copy the world's folder somewhere safe, before you do anything else.

3. If only the host's store is damaged, move it aside. Don't delete it, since it may still
   have backups that were never copied. Look at the disk too: a failing one damages the
   next store as well.

   ```sh
   sudo mv <store-folder> <store-folder>-damaged
   sudo install -d -o 1000 -g 1000 <store-folder>
   ```

4. [Bring the store back](#bring-it-back-from-the-offsite-store), and run `mcsctl backup`.
5. Start the hourly job again with `mcsctl install`.

## The host's store has lost backups

`mcsctl watch` says this when backups that should still be in the host's store are gone. It has
then taken nothing away from the offsite store. Only its own output and
[its log](README.md#when-something-fails) say so, and `mcsctl status` doesn't.

If it also says that protecting or checking the offsite store failed, that one may be damaged
too: follow [the steps for that](#it-is-damaged) first.

1. Find out what happened to the host's store. Look at its disk, and run `restic check` on it
   as [above](#it-is-damaged).
2. Bring back the backups that are gone, with the `restic copy` command
   [below](#bring-it-back-from-the-offsite-store). **Don't leave this for long.** Once they are so
   old that the host would have trimmed them by now, the hourly job trims them offsite too.
   If you moved a damaged offsite store aside, copy from that one. When the copy stops at a
   damaged backup, run it again with the IDs of the others at the end.

If nothing is gone, the warning can come from a backup job that failed, and a good
`mcsctl backup` ends it at the next copy. It can also come from a raised `MCS_KEEP_` or
`MCS_PROTECT_FOR` setting, and then it ends by itself.

## Bring it back from the offsite store

You lose only the backups that were made since the last offsite copy. `<store-folder>` has to
be there, empty, and owned by user 1000. From your Mac:

1. Make the store, and copy every backup into it:

   ```sh
   restic init --insecure-no-password -r sftp:<ssh-name>:<store-folder> \
     --from-repo <offsite-store> --from-insecure-no-password --copy-chunker-params
   restic copy --insecure-no-password -r sftp:<ssh-name>:<store-folder> \
     --from-repo <offsite-store> --from-insecure-no-password
   ```

   If the copy is cut off, run it again until it finishes, and only then go on.

2. Show the new store's `id`, set it as `MCS_STORE_ID` in the compose file, then commit and
   push:

   ```sh
   restic cat config --insecure-no-password -r sftp:<ssh-name>:<store-folder>
   ```

## The terrain's store

The backup of Distant Horizons' faraway terrain has a store of its own on the host, and
another offsite. Each holds only the newest terrain backup, and each run of the terrain job
removes the one before. So when the world's view is gone or has started again, don't run the
job: what a store still has is your only copy of the old view.

### The terrain's store is missing, or isn't the expected one

Look for the old one first, as [for the world's](#it-is-missing-or-isnt-the-expected-one):

- **The host's** is in `<terrain-store-folder>`, and its `id` has to be `MCS_TERRAIN_STORE_ID`
  in the compose file. If it is gone for good,
  [replace it](#replace-the-hosts-terrain-store).
- **The offsite one** is at `<terrain-offsite-store>`, and its `id` has to be the
  `terrain-offsite-store-id` that `mcsctl config` shows. If it is gone for good,
  [replace it](#replace-the-terrains-offsite-store).

### The terrain's store is damaged

1. On the Mac that makes the offsite copies, stop the hourly job, by step 1 of
   [it is damaged](#it-is-damaged).
2. Check the store on the host, then the offsite store from your Mac:

   ```sh
   restic -r <terrain-store-folder> --insecure-no-password check --read-data
   restic -r <terrain-offsite-store> --insecure-no-password check --read-data
   ```

   If neither has errors, the [jobs' log](README.md#when-something-fails) says what else went
   wrong, and you can go to step 4.

3. Move a damaged store aside, and don't delete it.
   - If only the host's is damaged, look at the disk too, then move it and
     [replace it](#replace-the-hosts-terrain-store):

     ```sh
     sudo mv <terrain-store-folder> <terrain-store-folder>-damaged
     ```

   - If only the offsite one is damaged, move it and
     [replace it](#replace-the-terrains-offsite-store).
   - If both are damaged and the world has the view that you want, do the same for both, the
     host's first.
   - If both are damaged and the view is gone or has started again, don't go on to step 4.
     Change nothing in either store, and
     [get the old view back first](#both-are-damaged-and-the-old-view-is-gone).

4. Start the hourly job again with `mcsctl install`. When both stores were damaged, do this only
   once the old view is safe in the world or you have given it up, and both stores are replaced.

### Both are damaged, and the old view is gone

The two damaged stores have the only copies of the old view, so change nothing in them until
that view is in the world, or you give it up.

1. Keep the monthly job from running. Holding the game doesn't do that, since the world can
   have new terrain files already. In the compose file, note the `cd.doco.job.schedule` of the
   `backup-terrain` service, and set it to `@every 87600h`, which never comes round and which the
   sample uses for the jobs that only `mcsctl` starts. Then commit and push.

2. Copy both store folders to the host, and from then on work only on the copies. Even a restore
   writes to the store that it is given, since it clears old locks. `<copies>` is the full path
   of a new folder on the host, outside the world and the stores, on a disk that you trust. Make
   it, and copy the host's store into it:

   ```sh
   sudo install -d -o 1000 -g 1000 <copies>
   sudo cp -a <terrain-store-folder> <copies>/host
   ```

   When the offsite store is a folder, copy it from your Mac:

   ```sh
   scp -r <terrain-offsite-store> <ssh-name>:<copies>/offsite
   ```

   When it is a location such as `sftp:`, copy its files to `<copies>/offsite` with what reaches
   that place, not with `restic`. User 1000 has to be able to read and write both copies:

   ```sh
   sudo chown -R 1000:1000 <copies>
   ```

3. Put the view into the world from one copy, by
   [from the terrain backup](restore.md#from-the-terrain-backup). Use the copy's folder in place
   of `<terrain-store-folder>`, and the ID of the store that it was copied from in place of
   `<terrain-store-ID>`: for the offsite one, that is `terrain-offsite-store-id`. That page says
   to bring a damaged host store back first, which doesn't apply here. If one copy fails, try
   the other.

4. Go on only when the old view is in the world, or you give it up because neither copy can be
   restored. Then move both damaged stores aside and replace them, the host's first, as for a
   world that has the view that you want:
   [the host's](#replace-the-hosts-terrain-store), then
   [the offsite one](#replace-the-terrains-offsite-store).

5. Put the job's old schedule back in the compose file, then commit and push. Go on with step 4
   of [the terrain's store is damaged](#the-terrains-store-is-damaged).

### Replace the host's terrain store

The new store goes where the old one was, in a folder that is empty and owned by user 1000.
From your Mac, make the folder if it isn't there:

```sh
ssh -t <ssh-name> sudo install -d -o 1000 -g 1000 <terrain-store-folder>
```

- **When the world still has the view that you want,** make a new store on the host, as in
  step 3 of [the backup stores](setup-server.md#the-backup-stores), set its `id` as
  `MCS_TERRAIN_STORE_ID` in the compose file, then commit and push. Then
  [start the terrain backup by hand](setup-server.md#start-the-terrain-backup-by-hand). That
  gives a newer backup than the offsite one.
- **When the view is gone or has started again,**
  [bring the store back](#bring-the-terrains-store-back) from the offsite one, **before the
  next monthly run**. A run that backs up the new view lets the next offsite copy take the
  place of the old one.

### Replace the terrain's offsite store

Make a new one as in step 4 of [the backup stores](setup-server.md#the-backup-stores), and
give `mcsctl` its ID, and its place if that is new:

```sh
mcsctl config set terrain-offsite-store-id <ID>
mcsctl config set terrain-offsite-store <terrain-offsite-store>
```

Then run `mcsctl watch`, which copies the host's terrain backup into it.

### Bring the terrain's store back

`<terrain-store-folder>` has to be there, empty, and owned by user 1000. From your Mac:

1. Make the store, and copy the backup into it:

   ```sh
   restic init --insecure-no-password -r sftp:<ssh-name>:<terrain-store-folder> \
     --from-repo <terrain-offsite-store> --from-insecure-no-password --copy-chunker-params
   restic copy --insecure-no-password -r sftp:<ssh-name>:<terrain-store-folder> \
     --from-repo <terrain-offsite-store> --from-insecure-no-password
   ```

   If the copy is cut off, run it again until it finishes, and only then go on.

2. Show the new store's `id`, set it as `MCS_TERRAIN_STORE_ID` in the compose file, then
   commit and push. The terrain job then accepts the store:

   ```sh
   restic cat config --insecure-no-password -r sftp:<ssh-name>:<terrain-store-folder>
   ```

3. The backup has a new ID in this store. List the store to find it:

   ```sh
   restic -r sftp:<ssh-name>:<terrain-store-folder> --insecure-no-password snapshots
   ```

To put the view into the world, follow
[from the terrain backup](restore.md#from-the-terrain-backup), before the next monthly run.
