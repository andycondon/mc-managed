# Rolling secrets

Use this to give a password or a key a new value, at once when somebody else may have seen
it. Work in the infra repo's clone, after a `git pull`, and not while a release or an undo
is going on.

`<host>` is the host's folder in the infra repo, which is `server` in the sample.
`<keys-folder>` is the folder on the host with Doco-CD's keys, `~/doco-cd/keys` after
[the setup](setup-server.md#doco-cd).

## The game's console password

This restarts the game, so pick a time when nobody is playing.

```sh
make roll-secret HOST=<host> NAME=RCON_PASSWORD
git commit -m "Roll the console password" <host>/secrets.env
git push
```

You are done when `mcsctl status` shows the game up again, after some minutes.

## Doco-CD's API key

The game stays up. `mcsctl` can't reach Doco-CD until the last step.

1. Make the new key:

   ```sh
   make roll-secret HOST=<host> NAME=DOCO_CD_API_KEY
   git commit -m "Roll Doco-CD's API key" <host>/secrets.env
   git push
   ```

2. Give it to Doco-CD, and restart that:

   ```sh
   printf -- '- {key: %s, role: write}\n' \
     "$(sops decrypt --extract '["DOCO_CD_API_KEY"]' <host>/secrets.env)" |
     ssh <ssh-name> 'cat > <keys-folder>/api-keys.yaml'
   ssh -t <ssh-name> sudo docker compose -p doco-cd restart
   ```

3. Give it to `mcsctl`, on each Mac that has it, and check it with `mcsctl status`:

   ```sh
   sops decrypt --extract '["DOCO_CD_API_KEY"]' <host>/secrets.env \
     > ~/Library/Application\ Support/mcsctl/doco-cd-api-key
   ```

## Doco-CD's deploy key

Doco-CD reads the infra repo with this ssh key.

1. On the host, make a new key beside the old one:

   ```sh
   cd <keys-folder>
   ssh-keygen -t ed25519 -N "" -C "<host> infra repo, read only" -f deploy-key-new
   cat deploy-key-new.pub
   ```

2. Add the line that it shows to the infra repo's deploy keys on GitHub, without write
   access.
3. On the host, put it in the old one's place, and restart Doco-CD:

   ```sh
   mv deploy-key-new deploy-key
   mv deploy-key-new.pub deploy-key.pub
   sudo docker compose -p doco-cd restart
   sudo docker compose -p doco-cd logs --follow
   ```

4. Once the log shows that it reads the repo without an error, delete the old key on GitHub.

## The host's age key

This key opens the host's secrets file.

1. In a folder outside any repository, run `age-keygen -o host.agekey`. Save the file in the
   password manager, because a lost host can't be rebuilt without it.
2. In `.sops.yaml`, put the public key that it shows in the place of the host's old one.
   Then lock the secrets file with it:

   ```sh
   sops updatekeys <host>/secrets.env
   sops rotate -i <host>/secrets.env
   ```

3. Give the key to the host before you push, or Doco-CD can't open the secrets:

   ```sh
   ssh <ssh-name> 'cat > <keys-folder>/host.agekey' < host.agekey
   ssh -t <ssh-name> sudo docker compose -p doco-cd restart
   ```

4. Commit `.sops.yaml` and the secrets file, and push. Doco-CD's log should show no error
   about the secrets. Then delete your copy of `host.agekey`.
5. **If the old key may have leaked, roll the console password and the API key too.** It
   still opens the older versions of the secrets file in the repo's history.
