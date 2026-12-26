# Rolling secrets

Use this to give a secret a new value: now and then, or at once when one may have
been seen by someone else.

The placeholders:

- `<ssh-name>`: the name ssh reaches the host by.
- `<host>`: the host's folder in the infra repo.
- `<infra-clone>` and `<secrets-file>`: your clone of the infra repo, and
  the host's secrets file in it.
- `<keys-folder>`: the folder on the host that holds Doco-CD's key files.

Your own age key has to be where `sops` finds it: see
[setup](setup-server.md#keys-secrets-and-the-image). Run the commands from
`<infra-clone>`, with nothing else changed in it, and not while a release or an
undo is going on. For anything that goes wrong, see
[troubleshooting](troubleshooting.md).

## The game's console password

This restarts the game, so pick a time when nobody is playing.

1. Give it a new value:

   ```sh
   git pull
   make roll-secret HOST=<host> NAME=RCON_PASSWORD
   ```

   You should see "RCON_PASSWORD has a new value".

2. Commit and push:

   ```sh
   git commit -m "Roll the console password" <secrets-file>
   git push
   ```

   Doco-CD restarts the game with the new password, after the usual warning in the
   chat.

3. Run `mcsctl status` until you see the game up. This can take several minutes.

## Doco-CD's API key

`mcsctl` can't reach Doco-CD between steps 2 and 4. The game stays up.

1. Give it a new value, then commit and push:

   ```sh
   git pull
   make roll-secret HOST=<host> NAME=DOCO_CD_API_KEY
   git commit -m "Roll Doco-CD's API key" <secrets-file>
   git push
   ```

   You should see "DOCO_CD_API_KEY has a new value", and the push succeed.

2. Doco-CD reads its key from a file on the host. Write the new one there, without
   showing it:

   ```sh
   printf -- '- {key: %s, role: write}\n' \
     "$(sops decrypt --extract '["DOCO_CD_API_KEY"]' <secrets-file>)" |
     ssh <ssh-name> 'cat > <keys-folder>/api-keys.yaml'
   ```

   You should see no output.

3. On the host, restart Doco-CD, with `sudo` in front if your login can't use Docker:

   ```sh
   docker compose -p doco-cd restart
   ```

   You should see its container restarted.

4. Give `mcsctl` the new key. This writes it to `mcsctl`'s
   settings folder:

   ```sh
   sops decrypt --extract '["DOCO_CD_API_KEY"]' <secrets-file> \
     > ~/Library/Application\ Support/mcsctl/doco-cd-api-key
   ```

5. Run `mcsctl status`. You should see the server's state. "refused the API key"
   means that one of the two files still has the old key.

## Doco-CD's deploy key

This is the ssh key that Doco-CD reads the infra repo with. It doesn't expire.
`<deploy-key>` is its file on the host.

1. On the host, make a new key beside the old one:

   ```sh
   ssh-keygen -t ed25519 -N "" -C "<host> infra repo, read only" -f <deploy-key>-new
   ```

2. Add `<deploy-key>-new.pub` to the infra repo's deploy keys on GitHub, without
   write access.
3. On the host, put the new key in the old one's place, and restart Doco-CD as above:

   ```sh
   mv <deploy-key>-new <deploy-key>
   mv <deploy-key>-new.pub <deploy-key>.pub
   ```

4. Read Doco-CD's log. You should see it poll the infra repo without an error.
5. Delete the old deploy key on GitHub.

## The host's age key

Do this when the host, or a copy of its key, may have been in someone else's hands.

1. Outside any repository, make a new key, and save it in the password manager:

   ```sh
   age-keygen -o host-new.agekey
   ```

   You should see its public key.

2. In the infra repo's `.sops.yaml`, put that public key in the place of the host's
   old one. Then lock the secrets file with it:

   ```sh
   sops updatekeys <secrets-file>
   sops rotate -i <secrets-file>
   ```

3. Give the host the new key before you push, or Doco-CD can't open the secrets.
   Put it in the place of the old key file in `<keys-folder>`, and restart Doco-CD
   as above.
4. Commit `.sops.yaml` and `<secrets-file>`, and push. Doco-CD's log should show no
   error about the secrets.
5. **The old key still opens the older versions in the repo's history.** If it may
   have leaked, also roll every secret above.
