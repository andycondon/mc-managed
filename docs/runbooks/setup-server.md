# Set up the server

Use this to set up a new host, the server machine, so that it runs the game from
the infra repo: your private repo that says what the host runs. To run
`mcsctl` on another Mac, for a server that already works, see
[Set up a Mac](setup-mac.md) instead.

You need restic, `sops` and `age` on your Mac, and Docker for the infra repo's check.

The placeholders:

- `<ssh-name>`: the name ssh reaches the host by.
- `<world-folder>`: the folder on the host for the world, mounted at `/data`.
- `<LEVEL>`: the world's folder in it, `LEVEL` in the compose file.
- `<store-folder>`: the folder on the host for the backup store, mounted at
  `/backups`. It has to be named `backups`, because the `status` job looks for it by
  that name in the folder above.
- `<exchange-folder>`: the folder on the host that the jobs and `mcsctl` share,
  mounted at `/exchange`.
- `<offsite-store>`: the offsite store, as restic names it: a full folder path,
  or a location such as `sftp:`.
- `<host>`: the host's folder in the infra repo.
- `<infra-clone>` and `<compose-file>`: your clone of the infra repo,
  and the game's compose file in it.
- `<secrets-file>`: the host's secrets file in the infra repo.

For anything that goes wrong, see [troubleshooting](troubleshooting.md).

## The host

1. Install Docker with Compose, and restic. `docker compose version` and
   `restic version` should each show a version.
2. Make the three folders:

   ```sh
   sudo mkdir -p <world-folder> <store-folder> <exchange-folder>
   sudo chown 1000:1000 <world-folder> <store-folder> <exchange-folder>
   ```

   You should see no output. The game and the jobs run as user 1000.

3. Check the login that `mcsctl` uses. It needs no Docker, only `curl`, and to
   read and write the store and the exchange folder. The simplest login is
   user 1000: `ssh <ssh-name> id -u` should then show 1000.

## The infra repo

The infra repo has a folder per host and in it one folder per service.

Run `make hooks` once in each clone, so that the repo's check runs before every
commit.

1. Start `<host>` as a copy of another host's folder: its `.doco-cd.yaml`, and the
   folders of Doco-CD and the game. In a new infra repo, start the game's compose file
   from [the sample](../../internal/mcsctl/infra/testdata/compose.yaml).
2. In the copy of `<compose-file>`, change:

   - the world, store and exchange folders, also where a job mounts the folder
     that holds them;
   - `MCS_STORE_ID` (you get it under "The backup stores"), `MEMORY` and the
     `mcs-guard` image;
   - the game's `replicas` to 0;
   - the first line of the game's `MOTD`, the server's description, which is what
     is before the `\n`. The first release writes the second line;
   - the game's `image` to plain `itzg/minecraft-server`. It can't be empty, or
     Compose refuses the whole project and no job is deployed;
   - `MCS_RELEASE`, `VERSION`, `MCS_DATA_VERSION`, `FABRIC_LOADER_VERSION` and
     `FABRIC_LAUNCHER_VERSION` to `""`;
   - each mod in `MODRINTH_PROJECTS` to its project alone, with no version.

   `mcsctl release` fills in all of these pins.

3. Check that the game publishes port 25565, and that each of the five jobs has its
   name as its `command`, such as `command: [backup]`, and these labels:

   ```yaml
   labels:
     cd.doco.job.enabled: "true"
     cd.doco.job.execution_mode: one_off
     cd.doco.job.schedule: "@every 87600h"
   ```

   That schedule means never. It is right for `protect`, `undo`, `status` and
   `record-copy`. For `backup`, the schedule is the nightly time with its time
   zone in it, since `TZ` doesn't set that, and one more label:

   ```yaml
   cd.doco.job.schedule: "CRON_TZ=<time-zone> 0 4 * * *"
   cd.doco.job.stop_services: minecraft
   ```

4. Check that the game's `.doco-cd.yaml` has a deploy `timeout` of 30m and, under
   `reconciliation`, a `restart_timeout` of 25m. `<host>`'s own `.doco-cd.yaml` has
   `auto_discovery` on, and leaves out Doco-CD's own folder.

`make -C <infra-clone> check` reads what is staged, so run `git add` before it.

## Keys, secrets and the image

1. In a folder outside any repository, make an age key for the host and one for
   yourself:

   ```sh
   age-keygen -o host.agekey
   age-keygen -o owner.agekey
   ```

   Each shows its public key. Keep both files in the password manager. Put yours
   where `sops` looks for it,
   `~/Library/Application Support/sops/age/keys.txt`.

2. In the infra repo's `.sops.yaml`, give the host's secrets file both public
   keys:

   ```yaml
   creation_rules:
     - path_regex: ^<host>/.*\.env$
       age: <host-public-key>,<owner-public-key>
   ```

3. From the infra repo's folder, run `sops <secrets-file>`. In the editor, set
   `RCON_PASSWORD` and `DOCO_CD_API_KEY`, each a long random value such as
   `openssl rand -hex 32` gives. After saving, the file should show their names
   and none of their values.
4. Get the image. GitHub builds it when a version tag is pushed. To make one, tag
   `main` in this repository:

   ```sh
   git fetch origin
   git tag <version> origin/main
   git push origin <version>
   ```

   The version starts with a `v`, such as `v0.1.0`. When the `ci` run for the tag is
   done, its summary on GitHub shows the `image:` line, with the digest in it. Put
   that in `<compose-file>` for the jobs.

   Pushing the tag also publishes a release of `mcplay` and `mcsctl`, in public,
   and the README's install lines then take it. It is out when
   [the releases page](https://github.com/andycondon/mc-managed/releases) shows
   the version as the latest. Every tag that starts with `v` is published that
   way, so don't push one to try something out.

   If the run fails, open it on GitHub. When a check failed or the tag isn't on
   `main`, nothing was published: fix that on `main` and push a new version. A
   job that failed for a passing reason can be run again from the run's page.
   The image and the release are separate jobs, so one can be out when the other
   failed. Don't run an old version's `release` job again once a newer version is
   out: it would make the old one the latest.

5. Let the host download the image. GitHub's registry makes a new image private, so
   open the package's settings there and change its visibility to public. It holds only
   `mcs-guard` and restic, no secrets and nothing of Minecraft's.

## The backup stores

Both stores are made once, by hand, with no password.

1. On the host, make its store and read its ID:

   ```sh
   sudo -u '#1000' restic init --insecure-no-password -r <store-folder>
   sudo -u '#1000' restic cat config --insecure-no-password -r <store-folder>
   ```

   You should see that a repository was created, and then its `id`. Set
   `MCS_STORE_ID` in `<compose-file>` to that ID.

2. From your Mac, make the offsite store with the host store's chunker
   settings, so that copied files aren't stored twice:

   ```sh
   restic init --insecure-no-password -r <offsite-store> \
     --from-repo sftp:<ssh-name>:<store-folder> \
     --from-insecure-no-password --copy-chunker-params
   restic cat config --insecure-no-password -r <offsite-store>
   ```

   You should see that a repository was created, and then its `id`. Keep that
   ID for `mcsctl install`.

## Doco-CD

1. Set up [Doco-CD](https://github.com/kimdre/doco-cd) on the host so that:

   - it polls the infra repo about every minute, with an ssh key of the host's that is
     a read-only deploy key of that repo on GitHub;
   - `DEPLOY_CONFIG_BASE_DIR` is `/<host>`;
   - it has the host's age key;
   - its API key is the one in the secrets file, with the write role, copied into a
     file on the host: Doco-CD can't read its own from the repo;
   - its API's port is on the loopback only.

2. Commit and push the infra repo:

   ```sh
   git -C <infra-clone> add .sops.yaml <host>
   make -C <infra-clone> check
   git -C <infra-clone> commit -m "Add the game on <host>"
   git -C <infra-clone> push
   ```

   Within a few minutes, Doco-CD's log should show that it deployed the project.
   The game stays down, and `mcsctl status` says that it is held until the first
   release.

## Your Mac

Set up `mcsctl` as in [Set up a Mac](setup-mac.md). You already have the clone
and the keys, so start with installing `mcsctl`.

## The world and the first release

1. If you have a world already, stop its server cleanly, then copy its data
   folder whole into `<world-folder>`, its `logs` folder too. On the host:

   ```sh
   sudo cp -a <old-data-folder>/. <world-folder>/
   sudo chown -R 1000:1000 <world-folder>
   ```

   You should see no output. The world is now in `<world-folder>/<LEVEL>`.

2. Make the first release, which fills in the pins and lifts the hold. For a world
   you brought, give the Minecraft version it already runs, and upgrade with a
   second release. An undo can't go back past the first release, so a world
   upgraded by the first one can't be undone:

   ```sh
   mcsctl release <minecraft-version>
   ```

   Check what it shows and say yes. The game should start.

3. Make a backup, then the first offsite copy:

   ```sh
   mcsctl backup
   mcsctl watch
   ```

   You should see "The backup was made at <time>." and that the offsite copy is
   made, or that none is due.

4. Run `mcsctl status`. It should show nothing that needs attention.
