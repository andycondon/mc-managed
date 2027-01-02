# Set up the server

Use this to set up your own server, with a world you have or a new one. You make an infra repo,
a private GitHub repo that says what the server machine, the host, runs. Doco-CD, a small
container on the host, keeps the host as the repo says.

You need:

- a host: an x86-64 machine with Linux, which you can reach with ssh and use `sudo` on;
- a GitHub account that your Mac reaches with ssh, and a password manager;
- on your Mac, git, Python 3 and Docker with Compose, and then
  `brew install restic sops age`.

This page uses the sample's names. `<ssh-name>` is the name ssh reaches the host by, and
`<infra-clone>` is the full path of your clone of the infra repo. `<offsite-store>` is where the
world's backups are copied to: a full folder path on your Mac, or a restic location such as
`sftp:`. `<terrain-offsite-store>` is the same for the terrain's backup, in another place.

The game starts only in [The world and the first release](#the-world-and-the-first-release), so
until then you can put any step right and do it again. The two sections after it are for the
terrain of the Distant Horizons mod.

## The host

1. Install Docker with Compose, restic 0.17 or newer, and curl. Ports 25565, for players, and
   8080, for Doco-CD, have to be free.
2. Make the folders for the world, the backups and the files that the programs share:

   ```sh
   sudo install -d -o 1000 -g 1000 /srv/minecraft/world /srv/minecraft/backups /srv/minecraft/exchange
   ```

   If you choose other folders, change them in the compose file too, with the one above the
   store that `status` mounts. Keep the name `backups`, by which `status` finds the store.

   With Distant Horizons, also make the folder for the backup of its faraway terrain:

   ```sh
   sudo install -d -o 1000 -g 1000 /srv/minecraft/terrain-backups
   ```

   If you choose another place, keep the name `terrain-backups` and put the folder beside
   `backups`. `status` looks for it only there, and otherwise reports the terrain store as missing.

   A job whose folder is missing can't start, so do this before the first push.

3. From your Mac, run `ssh <ssh-name> id -u`. It has to show 1000 without asking for a password.
   Otherwise run `ssh-copy-id <ssh-name>`, or log in as user 1000, who owns the backups.

## The infra repo

1. On GitHub, make a new **private** repository with nothing in it, not even a README.
2. Clone it, copy [the sample](../../samples/infra-repo) into it, and turn on the check that runs
   before each commit:

   ```sh
   git clone git@github.com:<you>/<infra-repo>.git <infra-clone>
   git clone https://github.com/andycondon/mc-managed.git
   cp -R mc-managed/samples/infra-repo/. <infra-clone>/
   make -C <infra-clone> hooks
   ```

## Keys and secrets

1. In a folder outside any repository, make an age key for the host and one for yourself. Either
   one opens the encrypted secrets file:

   ```sh
   age-keygen -o host.agekey
   age-keygen -o owner.agekey
   mkdir -p ~/Library/Application\ Support/sops/age
   (umask 077; cat owner.agekey >> ~/Library/Application\ Support/sops/age/keys.txt)
   ```

   **Save both files in the password manager.** You need them if the host or this Mac is lost.

2. In `<infra-clone>/.sops.yaml`, put in the two public keys that `age-keygen` showed.
3. From `<infra-clone>`, make the secrets file, with a random password for the game's console and
   a random key for Doco-CD:

   ```sh
   printf 'RCON_PASSWORD=%s\nDOCO_CD_API_KEY=%s\n' \
     "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" |
     sops encrypt --filename-override server/secrets.env \
       --input-type dotenv --output-type dotenv > server/secrets.env
   ```

## The backup stores

The stores have no password, so anyone who can read their files can read the backups.

1. On the host, as user 1000, make its store and show its `id`:

   ```sh
   restic init --insecure-no-password -r /srv/minecraft/backups
   restic cat config --insecure-no-password -r /srv/minecraft/backups
   ```

2. From your Mac, make the offsite store and show its `id`:

   ```sh
   restic init --insecure-no-password -r <offsite-store> \
     --from-repo sftp:<ssh-name>:/srv/minecraft/backups \
     --from-insecure-no-password --copy-chunker-params
   restic cat config --insecure-no-password -r <offsite-store>
   ```

3. With Distant Horizons, on the host, as user 1000, make the terrain's store and show its `id`:

   ```sh
   restic init --insecure-no-password -r /srv/minecraft/terrain-backups
   restic cat config --insecure-no-password -r /srv/minecraft/terrain-backups
   ```

   It keeps only the newest backup, but needs about twice the size of the terrain files, for
   while both the old and the new one are there.

4. With Distant Horizons, from your Mac, make the terrain's offsite store and show its `id`. It
   takes its chunker settings from the terrain's store on the host, so make that one first:

   ```sh
   restic init --insecure-no-password -r <terrain-offsite-store> \
     --from-repo sftp:<ssh-name>:/srv/minecraft/terrain-backups \
     --from-insecure-no-password --copy-chunker-params
   restic cat config --insecure-no-password -r <terrain-offsite-store>
   ```

   It is a store of its own, never the world's. It too needs about twice the size of the terrain
   files, while both backups are there: about 16 GB for 8 GB of them.

## Your own values

1. In `server/minecraft/compose.yaml`, set what the comments call yours. `MCS_STORE_ID` is the
   `id` of the host's store. For a world you bring, `LEVEL` is the name of its folder, and
   `MODRINTH_PROJECTS` has to list the mods it is played with, or what they added can go from the
   world. `EULA: "TRUE"` accepts [Minecraft's licence terms](https://www.minecraft.net/eula).

   With Distant Horizons, set `MCS_TERRAIN_STORE_ID`, in `x-job-settings`, to the `id` of the
   terrain's store. The `backup-terrain` service's `MCS_STORE_ID` repeats it through the anchor.
   Without Distant Horizons, leave it empty and delete that service. If you take the service out
   later, clear `MCS_TERRAIN_STORE_ID` too, or the terrain's warnings stay on.

   Leave the other empty values and `replicas: 0` alone, since the first release sets them.

2. In `server/doco-cd/host-compose.yaml`, set `url` to your infra repo's ssh address.
3. Commit and push:

   ```sh
   git add --all
   git commit -m "Add the server"
   git push -u origin main
   ```

## Doco-CD

1. From your Mac, make a key on the host for reading the infra repo:

   ```sh
   ssh <ssh-name> 'umask 077; mkdir -p doco-cd/keys &&
     ssh-keygen -q -t ed25519 -N "" -C "server infra repo, read only" -f doco-cd/keys/deploy-key &&
     cat doco-cd/keys/deploy-key.pub'
   ```

   On GitHub, add the line that it shows to the infra repo under **Settings > Deploy keys**,
   without write access.

2. From the folder that has `host.agekey`, give the host its age key:

   ```sh
   ssh <ssh-name> 'umask 077; cat > doco-cd/keys/host.agekey' < host.agekey
   ```

   With both age keys in the password manager, delete the two files from that folder.

3. From `<infra-clone>`, give Doco-CD its API key and start it:

   ```sh
   printf -- '- {key: %s, role: write}\n' \
     "$(sops decrypt --extract '["DOCO_CD_API_KEY"]' server/secrets.env)" |
     ssh <ssh-name> 'umask 077; cat > doco-cd/keys/api-keys.yaml'
   scp server/doco-cd/host-compose.yaml <ssh-name>:doco-cd/
   ssh -t <ssh-name> 'cd doco-cd && sudo docker compose --file host-compose.yaml up --detach'
   ssh -t <ssh-name> sudo docker compose -p doco-cd logs --follow
   ```

   Within a few minutes the log should say "job completed successfully". The game stays down.
   After you change a file in `keys`, run `sudo docker compose -p doco-cd restart` on the host.

## Your Mac

Follow [Set up a Mac](setup-mac.md) from step 5 to step 8. `mcsctl status` should then show the
game down and held, with no backup and no offsite copy.

## The world and the first release

1. If you bring a world, stop its old server cleanly. Then copy that server's data folder, which
   holds the world's folder, to the host. Take `logs` along, since the release reads there that
   the last stop was clean:

   ```sh
   COPYFILE_DISABLE=1 tar -C <old-data-folder> --exclude ./mods -cf - . |
     ssh <ssh-name> tar -C /srv/minecraft/world -xf -
   ssh <ssh-name> ls /srv/minecraft/world/<LEVEL>/level.dat
   ```

   The last line has to find `level.dat`. Otherwise `LEVEL` is wrong, and the game would make a
   new world. Keep the old folder until you have a backup.

2. Make the first release, which starts the game:

   ```sh
   mcsctl release <minecraft-version>
   ```

   **For a world you bring, give the Minecraft version that it runs now**, and upgrade with a
   second release. An undo can't go back past the first one.

   If the release is refused, put the cause right and run the same command again. **Leave
   `replicas` at 0**, because a game with no version set runs the newest Minecraft and converts
   the world to it. If the last stop was cut short, start the old server, stop it cleanly and
   copy its folder again. To give another version or flag instead, first set `MCS_NEXT_VERSION`
   in the compose file back to `""`, then commit and push.

3. Run `mcsctl backup`, and then `mcsctl watch`, which makes the first offsite copy.
4. You are done when `mcsctl status` shows the game up and nothing that needs attention, which
   can take several minutes.

   With Distant Horizons, one warning stays until the first terrain backup is made: "there is no
   terrain backup". The job makes one on its monthly schedule, or you can
   [start it by hand](#start-the-terrain-backup-by-hand). It refuses while the world has no
   terrain files, so in a new world wait until Distant Horizons has made some.

[Running your server](../guide/running-your-server.md) says how to look after it from here.

## Add the terrain backup to a server that is already set up

This is for a server with Distant Horizons that has no `backup-terrain` service yet.

1. From your Mac, make the folder for the terrain's store, then the store, and show its `id`.
   `<ssh-name>` has to log in as user 1000, as in step 3 of [the host](#the-host): the login that
   makes the store owns its files, and the jobs run as user 1000.

   ```sh
   ssh -t <ssh-name> sudo install -d -o 1000 -g 1000 /srv/minecraft/terrain-backups
   restic init --insecure-no-password -r sftp:<ssh-name>:/srv/minecraft/terrain-backups
   restic cat config --insecure-no-password -r sftp:<ssh-name>:/srv/minecraft/terrain-backups
   ```

   The store needs about twice the size of the terrain files, for while both the old and the new
   backup are there.

2. In a current clone of `mc-managed`, open
   [the sample's compose file](../../samples/infra-repo/server/minecraft/compose.yaml). In your
   `server/minecraft/compose.yaml`:
   - move the jobs' `image` line, in `x-job`, to an `mcs-guard` release that has the
     `backup-terrain` command and the terrain's warnings;
   - copy the sample's three terrain settings, `MCS_TERRAIN_STORE_ID` with its anchor and the two
     `MCS_WARN_IF_NO_TERRAIN_` ones, into `x-job-settings`, and set `MCS_TERRAIN_STORE_ID` to the
     `id` from step 1;
   - copy the sample's `backup-terrain` service, whose `MCS_STORE_ID` repeats that `id` through
     the anchor, and set the time zone in its schedule.
3. Copy [the sample's check](../../samples/infra-repo/tools/check.py) over your
   `tools/check.py`, so that it checks the new job's mount too.
4. Get your Mac ready for the offsite copy, before the push that adds the job. Update `mcsctl`,
   make the terrain's offsite store and show its `id`:

   ```sh
   mcsctl update
   restic init --insecure-no-password -r <terrain-offsite-store> \
     --from-repo sftp:<ssh-name>:/srv/minecraft/terrain-backups \
     --from-insecure-no-password --copy-chunker-params
   restic cat config --insecure-no-password -r <terrain-offsite-store>
   ```

   It is a store of its own, never the world's, and needs about twice the size of the terrain
   files while both backups are there: about 16 GB for 8 GB of them. Then give `mcsctl` its
   place and that `id`:

   ```sh
   mcsctl config set terrain-offsite-store <terrain-offsite-store>
   mcsctl config set terrain-offsite-store-id <terrain-offsite-store-ID>
   ```

5. From `<infra-clone>`, commit and push:

   ```sh
   git add server/minecraft/compose.yaml tools/check.py
   git commit -m "Add the terrain backup"
   git push
   ```

6. Once Doco-CD has taken up the commit, which takes a minute or so, start the job once by hand,
   as below.
7. When that backup is done, run `mcsctl watch`, which makes the first offsite copy of it.

## Start the terrain backup by hand

**Don't start the job when the world's faraway view is gone or has started again.** A run saves
what the world has now and removes the backup before it. The next `mcsctl watch`, which your Mac
runs every hour, then replaces the offsite one too, and the old view is lost.
[Put the old view back](restore.md#from-the-terrain-backup) first, before the next monthly run,
which does the same.

The job runs on its schedule, but you can also start it, through Doco-CD's API. Doco-CD stops
the game for it, after the usual warning to anyone on, and starts it again after. `<stack>` is
the name of the stack, `minecraft` in the sample.

1. From `<infra-clone>`, ask for the job. The key goes through the pipe, so that it doesn't show
   in the host's process list:

   ```sh
   printf 'x-api-key: %s\n' "$(sops decrypt --extract '["DOCO_CD_API_KEY"]' server/secrets.env)" |
     ssh <ssh-name> "curl -sS -X POST -H @- 'http://127.0.0.1:8080/v1/api/job/<stack>-backup-terrain-1/run?wait=false'"
   ```

   The request returns at once, before the job has run. The job waits its turn behind any other
   job or deploy on the stack. Then the game is stopped, with up to 5 minutes' warning when
   somebody is on, and several GB are copied. So it can take many minutes.

2. Follow the log until the job ends:

   ```sh
   ssh <ssh-name> journalctl -f -t mcs-guard
   ```

   `mcs-guard` writes its line about the terrain only when the job ends. Meanwhile,
   `mcsctl status` says which job is running.

3. Wait for a line about the terrain that is newer than your request. The nightly backup's
   "The world is backed up" isn't it. A good run says "The terrain is backed up" or "The
   terrain hasn't changed since backup". A bad one says "the terrain backup refused" or "the
   terrain backup failed", and why. Then press Ctrl-C.
4. If no such line comes and `mcsctl status` shows no job running, check `<stack>`. Doco-CD
   takes the request before it looks for the job, so a wrong name looks like success. If the
   name is right, look in Doco-CD's log on the host:

   ```sh
   sudo docker compose -p doco-cd logs --tail 100
   ```
