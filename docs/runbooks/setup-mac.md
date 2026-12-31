# Set up a Mac

Use this to look after a server that already works from another Mac. For a new server, start
with [Set up the server](setup-server.md). For a Mac that only plays, see
[its own page](setup-play-only-mac.md).

1. Install the tools with `brew install restic sops age`.
2. Make `ssh <ssh-name>` reach the server without asking for a password. Add this Mac's public
   key to `~/.ssh/authorized_keys` on the server, from a machine that can still log in.
3. Get your age key from the password manager. Save it in
   `~/Library/Application Support/sops/age/keys.txt`, below any keys already there, and run
   `chmod 600` on that file.
4. Clone the infra repo, and turn on its check:

   ```sh
   git clone <infra-repo> <infra-clone>
   make -C <infra-clone> hooks
   ```

5. Install `mcsctl` and `mcplay`:

   ```sh
   curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcsctl.sh | sh
   ```

6. From `<infra-clone>`, give `mcsctl` the key to Doco-CD, which runs things on the server:

   ```sh
   mkdir -p ~/Library/Application\ Support/mcsctl
   (umask 077; sops decrypt --extract '["DOCO_CD_API_KEY"]' <host>/secrets.env \
     > ~/Library/Application\ Support/mcsctl/doco-cd-api-key)
   ```

7. Give it its settings. On a Mac that still works, `mcsctl config` shows them all. If an
   offsite store, the world's or the terrain's, is a folder on the old Mac,
   [move it](#move-an-offsite-store-from-the-old-mac) first.

   ```sh
   mcsctl install --ssh-name <ssh-name> --stack <stack> \
     --exchange-folder <exchange-folder> --api-port <port> \
     --infra-clone <infra-clone> --compose-file <host>/minecraft/compose.yaml \
     --allowed-licences <licences> \
     --offsite-store <offsite-store> --offsite-store-id <offsite-store-ID>
   ```

   Only when the server backs up its terrain, that is, when its compose file has a
   `backup-terrain` service, add these two flags to that command:

   ```sh
   --terrain-offsite-store <terrain-offsite-store> \
     --terrain-offsite-store-id <terrain-offsite-store-ID>
   ```

   | Value | Where to find it | In the sample |
   |---|---|---|
   | `<host>` | the server's folder in the infra repo | `server` |
   | `<stack>` | `name` in the game's `.doco-cd.yaml` | `minecraft` |
   | `<exchange-folder>` | what the jobs mount at `/exchange`, in the compose file | `/srv/minecraft/exchange` |
   | `<port>` | the port in Doco-CD's compose file | `8080` |
   | `<licences>` | your choice: a release refuses a mod with any other | `MIT,Apache-2.0` |
   | `<offsite-store>` | a folder's full path, or a restic location such as `sftp:` | |
   | `<offsite-store-ID>` | `id` in `restic cat config --insecure-no-password -r <offsite-store>` | |
   | `<terrain-offsite-store>` | the terrain's own store, not the world's: a folder's full path, or a restic location | |
   | `<terrain-offsite-store-ID>` | `id` in `restic cat config --insecure-no-password -r <terrain-offsite-store>` | |

8. Run `mcsctl status`, which should show how the server is. If another Mac has made the offsite
   copies until now, [stop its job](#stop-the-offsite-job-on-the-old-mac).

To play on this Mac too, follow [Set up a Mac that only plays](setup-play-only-mac.md) from its
step 2.

## Stop the offsite job on the old Mac

`mcsctl install` also starts an hourly job that makes the offsite copies and updates `mcsctl`. Only
one Mac should make them, since each trims the world's store by the keep counts in its own clone,
which may be old. Stop the job on the old one:

```sh
launchctl bootout gui/$(id -u)/mcsctl.watch
rm ~/Library/LaunchAgents/mcsctl.watch.plist
```

From then on, update `mcsctl` there with `mcsctl update`.

**Erase that Mac before you give it away**: it holds your age key, the key to Doco-CD and an ssh
key that the server accepts. If an offsite store, the world's or the terrain's, is a folder on
it, [move each such store](#move-an-offsite-store-from-the-old-mac) first.

## Move an offsite store from the old Mac

**Don't make a new store, and don't wipe the old Mac before this is done.** The old store may
have backups that the server no longer has.

This holds for the terrain's offsite store too, when it is a folder: if both stores are folders
on the old Mac, move both.

1. [Stop the job](#stop-the-offsite-job-on-the-old-mac) on the old Mac, so that nothing changes
   the store while you copy it.
2. Copy the store's whole folder to this Mac, for example with an external disk. It keeps its ID.
   A folder that a cloud drive keeps on both Macs is here already, once it has finished syncing.
3. See that the copy is whole:

   ```sh
   restic -r <offsite-store> --insecure-no-password check --read-data
   ```

   For the terrain's store, give `<terrain-offsite-store>` in place of `<offsite-store>`.

4. Go on with step 7 above, and give the folder's place on this Mac. After that, `mcsctl watch`
   should say that a copy is made or that none is due.
