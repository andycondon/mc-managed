# Set up the server

Use this to set up your own server, with a world you have or a new one. You make an
infra repo, a private GitHub repo that says what the host, the server machine, runs.
Doco-CD, a small container on the host, then keeps the host as the repo says. To run
`mcsctl` on another Mac, for a server that already works, see
[Set up a Mac](setup-mac.md) instead.

You need:

- a host: an x86-64 machine with Linux, since the `mcs-guard` image is built for no
  other kind, that you can log in to with ssh and use `sudo` on;
- a GitHub account that your Mac reaches with ssh, and a password manager;
- on your Mac, git, and for the infra repo's check Docker with Compose and Python 3.
  Then run `brew install restic sops age`.

The placeholders:

- `<ssh-name>`: the name ssh reaches the host by.
- `<infra-clone>`: the full path of your clone of the infra repo.
- `<compose-file>`: the game's compose file in it, `server/minecraft/compose.yaml`.
- `<world-folder>`: the folder on the host for the world, `/srv/minecraft/world`.
- `<LEVEL>`: the world's own folder in it, `LEVEL` in the compose file.
- `<store-folder>`: the folder on the host for the backup store, `/srv/minecraft/backups`.
  It has to be named `backups`, because the `status` job looks for it by that name.
- `<exchange-folder>`: the folder on the host that the jobs and `mcsctl` share,
  `/srv/minecraft/exchange`.
- `<offsite-store>`: where the backups are copied to, as restic names it: a full
  folder path on your Mac, or a location such as `sftp:`.

The game starts only in the last section, so until then you can put any step right and do
it again. For other problems, see [troubleshooting](troubleshooting.md).

## The host

1. Install Docker with Compose, restic 0.17 or newer, and curl. Check them:

   ```sh
   docker compose version
   restic version
   curl --version
   ```

   Each should show a version. An older restic doesn't know the
   `--insecure-no-password` used below. Ports 25565, for players, and 8080, for
   Doco-CD, have to be free.

2. Make the three folders:

   ```sh
   sudo mkdir -p <world-folder> <store-folder> <exchange-folder>
   sudo chown 1000:1000 <world-folder> <store-folder> <exchange-folder>
   ```

   You should see no output. The game and the jobs run as user 1000.

3. From your Mac, check the login that `mcsctl` will use:

   ```sh
   ssh <ssh-name> id -u
   ```

   It should show 1000, without asking for a password: `mcsctl` can't type one. If it
   asks, run `ssh-copy-id <ssh-name>`, after `ssh-keygen` if you have no ssh key. If it
   shows another number, log in as user 1000, because restic lets only the owner of the
   store's files read them.

## The infra repo

1. On GitHub, make a new **private** repository with nothing in it, not even a README.
2. Clone it, copy [the sample](../../samples/infra-repo) into it, and turn on its check:

   ```sh
   git clone git@github.com:<you>/<infra-repo>.git <infra-clone>
   git clone https://github.com/andycondon/mc-managed.git
   cp -R mc-managed/samples/infra-repo/. <infra-clone>/
   make -C <infra-clone> hooks
   ls -A <infra-clone>
   ```

   Git warns that the repository is empty. You should then see `.git`,
   `.sops.yaml`, `Makefile`, `hooks`, `server` and `tools`. The check now runs before
   every commit in this clone.

The `server` folder is your host's. Keep its name, which the commands below use. To
change it, rename the folder, and change `server` in `.sops.yaml`, in the folder's own
`.doco-cd.yaml` and in `DEPLOY_CONFIG_BASE_DIR` in `doco-cd/host-compose.yaml`.

## Keys, secrets and the image

1. In a folder outside any repository, make an age key for the host and one for
   yourself. Either opens the encrypted secrets file:

   ```sh
   age-keygen -o host.agekey
   age-keygen -o owner.agekey
   ```

   Each shows its public key. Save both files in the password manager. Then put yours
   where `sops` looks for it:

   ```sh
   mkdir -p ~/Library/Application\ Support/sops/age
   (umask 077; cat owner.agekey >> ~/Library/Application\ Support/sops/age/keys.txt)
   ```

2. In `<infra-clone>/.sops.yaml`, put the two public keys in the place of
   `<host-public-key>` and `<owner-public-key>`.
3. Make the secrets file, with a random password for the game's console and a random key
   for Doco-CD's API. Neither is shown:

   ```sh
   cd <infra-clone>
   printf 'RCON_PASSWORD=%s\nDOCO_CD_API_KEY=%s\n' \
     "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" |
     sops encrypt --filename-override server/secrets.env \
       --input-type dotenv --output-type dotenv > server/secrets.env
   sops decrypt server/secrets.env > /dev/null && echo "it opens"
   cat server/secrets.env
   ```

   You should see "it opens", then both names, each with a value that starts with
   `ENC[`, and some lines of `sops`' own. If `sops` says "unknown recipient type", a
   public key in `.sops.yaml` is wrong: correct it and run this again.

4. Leave the jobs' image as it is: the sample names the published `mcs-guard` image,
   which the host downloads without signing in. To use a newer one later, put its version
   and digest, from
   [the package's page](https://github.com/andycondon/mc-managed/pkgs/container/mcs-guard),
   in the line `image: ghcr.io/andycondon/mcs-guard:<version>@<digest>` in
   `<compose-file>`.

## The backup stores

Both stores are made once, by hand, with no password. Anyone who can read a store's
files can read the backups.

1. On the host, as user 1000, make its store and read its ID:

   ```sh
   restic init --insecure-no-password -r <store-folder>
   restic cat config --insecure-no-password -r <store-folder>
   ```

   You should see that a repository was created, and then its `id`, 64 digits and
   letters. Keep it for the next section. Ignore restic's warning about losing the
   password: there is none.

2. From your Mac, make the offsite store. It takes over how the host's store cuts up
   files, so that copied files aren't stored twice:

   ```sh
   restic init --insecure-no-password -r <offsite-store> \
     --from-repo sftp:<ssh-name>:<store-folder> \
     --from-insecure-no-password --copy-chunker-params
   restic cat config --insecure-no-password -r <offsite-store>
   ```

   You should see that a repository was created, and then its `id`. Keep that ID for
   `mcsctl install`.

## Your own values

1. In `<compose-file>`, set:

   - `MCS_STORE_ID`: the host store's `id`;
   - `LEVEL`: for a world you bring, the name of its folder;
   - `MODRINTH_PROJECTS`: your mods, by their names on Modrinth and with no versions. For
     a world you bring, list the mods it is played with;
   - `MOTD`, the server's description, and `MEMORY`;
   - your time zone, both in the `backup` job's schedule and in its `TZ`;
   - the three folders, only if yours differ. Then also change the folder that `status`
     mounts at `/host`: it is the one above the store.

   Leave the empty pins, the game's image and `replicas: 0` alone: the first release
   sets them. `EULA: "TRUE"` says that you accept
   [Minecraft's licence terms](https://www.minecraft.net/eula).

2. In `server/doco-cd/host-compose.yaml`, set `url` to your infra repo's ssh address.
3. Look for values that are still missing. The check doesn't notice them:

   ```sh
   cd <infra-clone>
   git add --all
   git grep --cached -nE '<you>|<infra-repo>|-public-key>|MCS_STORE_ID: ""'
   ```

   You should see no output. Otherwise set what it shows.

4. Check, commit and push. `make check` reads what is staged, so run `git add` again
   after every edit:

   ```sh
   make check
   git commit -m "Add the server"
   git push -u origin main
   ```

   `make check` shows only what is wrong. You should then see the commit, and the push
   of `main`.

## Doco-CD

Doco-CD's files go in a `doco-cd` folder in your login's home on the host. Where
[rolling secrets](rolling-secrets.md) says `<keys-folder>`, that is `~/doco-cd/keys`.

1. From your Mac, make an ssh key on the host for reading the infra repo, called a
   deploy key:

   ```sh
   ssh <ssh-name> 'umask 077; mkdir -p doco-cd/keys &&
     ssh-keygen -q -t ed25519 -N "" -C "server infra repo, read only" -f doco-cd/keys/deploy-key &&
     cat doco-cd/keys/deploy-key.pub'
   ```

   You should see its public half, a line that starts with `ssh-ed25519`.

2. On GitHub, add that line to the infra repo under **Settings > Deploy keys**. Leave
   "Allow write access" off.
3. Copy the host's age key there, from the folder that has `host.agekey`:

   ```sh
   ssh <ssh-name> 'umask 077; cat > doco-cd/keys/host.agekey' < host.agekey
   ```

   You should see no output. With both age keys in the password manager, delete
   `host.agekey` and `owner.agekey` from that folder.

4. From `<infra-clone>`, give Doco-CD its API key, and check the files:

   ```sh
   printf -- '- {key: %s, role: write}\n' \
     "$(sops decrypt --extract '["DOCO_CD_API_KEY"]' server/secrets.env)" |
     ssh <ssh-name> 'umask 077; cat > doco-cd/keys/api-keys.yaml'
   ssh <ssh-name> ls -l doco-cd/keys
   ```

   You should see `api-keys.yaml`, `deploy-key`, `deploy-key.pub` and `host.agekey`,
   each with `-rw-------`: only you can read them, and root, which Doco-CD runs as.

5. Start Doco-CD, still from `<infra-clone>`:

   ```sh
   scp server/doco-cd/host-compose.yaml <ssh-name>:doco-cd/
   ssh -t <ssh-name> 'cd doco-cd && sudo docker compose --file host-compose.yaml up --detach'
   ssh -t <ssh-name> sudo docker compose -p doco-cd logs --follow
   ```

   Within a few minutes the log should say "deploying stack", then "job completed
   successfully". Ctrl-C leaves the log. The game stays down.

   "job completed with errors" comes with the reason. If it can't read the repo, check
   `url` and the deploy key. If it can't open the secrets, `host.agekey` isn't the key
   in `.sops.yaml`. After a change to a file in `keys`, run
   `sudo docker compose -p doco-cd restart` on the host. After a change to
   `host-compose.yaml`, do this step again.

To undo this section, run `sudo docker compose -p doco-cd down` on the host, and delete
the deploy key on GitHub.

## Your Mac

Follow [Set up a Mac](setup-mac.md) from its step 6, installing `mcsctl`, to its step 9,
`mcsctl status`. The steps before those are done, but for Prism Launcher, and those after
them are for playing: leave them until the game is up. With the sample's names, the
values are:

| Value | Yours |
|---|---|
| `<host>` | `server` |
| `<stack>` | `minecraft` |
| `<exchange-folder>` | `/srv/minecraft/exchange` |
| `<port>` | `8080` |
| `<licences>` | your choice, such as `MIT,Apache-2.0`: a release refuses a mod with any other |
| `<offsite-store-ID>` | the offsite store's `id` |

`mcsctl status` should show the game down, and say that it is held and that there is no
backup and no offsite copy. That is right until the next section is done.

## The world and the first release

1. If you have a world already, stop its server cleanly. Then copy that server's data
   folder, which holds the world's folder and `logs`, to the host. The first release
   reads in `logs` that the last stop was clean. Leave `mods` out, since the game
   downloads the mods you listed. Bring the folder to your Mac first if it is on another
   computer, then:

   ```sh
   COPYFILE_DISABLE=1 tar -C <old-data-folder> --exclude ./mods -cf - . |
     ssh <ssh-name> tar -C <world-folder> -xf -
   ssh <ssh-name> ls <world-folder>/<LEVEL>/level.dat
   ```

   You should see the path of `level.dat`. Keep the old folder until you have a backup.

   If the folder is on the host already, copy it there instead, as user 1000:

   ```sh
   sudo tar -C <old-data-folder> --exclude ./mods -cf - . | tar -C <world-folder> -xf -
   ```

2. Make the first release, which fills in the pins and starts the game:

   ```sh
   mcsctl release <minecraft-version>
   ```

   **For a world you brought, give the Minecraft version it already runs**, and upgrade
   with a second release. An undo can't go back past the first one.

   Check what it shows and answer `y`. You should see "The release <release> is done,
   and the game is up." If the game doesn't come up, see
   [a game that keeps crashing](crashing-game.md).

   If the release is refused, the game stays down. **Leave `replicas` at 0, even if a
   message says to set it to 1**: there is no earlier release to go back to. Fix the
   cause, from [when a release is refused](release.md#when-a-release-is-refused), and
   run the same command again.

   To give another version, or to add `--accept-cut-stop`, first take back the hold. In
   `<compose-file>`, set each `MCS_NEXT_` setting and `MCS_ACCEPT_CUT_STOP` of the
   `protect` job back to `""`. Then:

   ```sh
   git -C <infra-clone> commit -m "Take back the hold" <compose-file>
   git -C <infra-clone> push
   ```

   You should see the commit made and the push succeed.

3. Make a backup, then the first offsite copy:

   ```sh
   mcsctl backup
   mcsctl watch
   ```

   You should see "The backup was made at <time>." and that the offsite copy is
   made, or that none is due.

4. Run `mcsctl status` until it shows the game up and nothing that needs attention. The
   backup stopped the game, so this can take several minutes.

[Running your server](../guide/running-your-server.md) says how to look after it from
here.
