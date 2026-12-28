# The backup store is missing or damaged

Use this when a message says that a backup store is missing, isn't the expected one, is
damaged or has lost backups. The game can go on running meanwhile, but while the host's store
is missing or damaged, don't count on a new backup.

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
