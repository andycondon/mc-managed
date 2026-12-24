# Set up a Mac

For a Mac that only plays, see
[Set up a Mac that only plays](setup-play-only-mac.md) instead.

Use this to run `mcsctl` from another Mac, for a server that already works. For a new server, start with [Set up the server](setup-server.md).

The placeholders:

- `<ssh-name>`: the name ssh reaches the server by.
- `<infra-repo>` and `<infra-clone>`: the infra repo's address on GitHub, and the folder
  for this Mac's clone of it.
- `<host>`: the server's folder in the infra repo.
- `<offsite-store>`: the offsite store, as restic names it: a full folder path, or a
  location such as `sftp:`.
- `<pack>`: the name of the pack this Mac plays with.
- `<set-file>`: the file of that pack's set for the server's Minecraft version, as
  it arrived on this Mac. Another Mac that plays the pack has it at
  `~/Library/Application Support/mcsctl/packs/<pack>/<minecraft-version>.json`.
- `<minecraft-version>`: the server's Minecraft version, such as 1.21.11.

For anything that goes wrong, see [troubleshooting](troubleshooting.md).

1. Install the tools:

   ```sh
   brew install go restic sops age
   ```

2. If you will play on this Mac, install Prism Launcher, then open it once and sign in to Microsoft there:

   ```sh
   brew install --cask prismlauncher
   ```

3. Make `ssh <ssh-name>` reach the server. A new Mac has a new ssh key, so add its public half to `~/.ssh/authorized_keys` on the server, from a machine that can still log in.
4. Get your age key from the password manager, and save it as `~/Library/Application Support/sops/age/keys.txt`, readable only by you (`chmod 600`).
5. Clone the infra repo, and turn on its check:

   ```sh
   git clone <infra-repo> <infra-clone>
   make -C <infra-clone> hooks
   ```

6. From a clone of this repo, build `mcsctl` and put it in a folder on your PATH:

   ```sh
   make build
   cp dist/mcsctl <folder-on-your-PATH>
   ```

7. Give `mcsctl` Doco-CD's API key. From `<infra-clone>`:

   ```sh
   mkdir -p ~/Library/Application\ Support/mcsctl
   (umask 077; sops decrypt --extract '["DOCO_CD_API_KEY"]' <host>/secrets.env \
     > ~/Library/Application\ Support/mcsctl/doco-cd-api-key)
   ```

8. Set it up. If the old Mac still works, `mcsctl config` there shows every value:

   ```sh
   mcsctl install --ssh-name <ssh-name> --stack <stack> \
     --exchange-folder <exchange-folder> --api-port <port> \
     --infra-clone <infra-clone> --compose-file <host>/minecraft/compose.yaml \
     --allowed-licences <licences> \
     --offsite-store <offsite-store> --offsite-store-id <offsite-store-ID> \
     --pack <pack> --game-address <game-address>
   ```

   | Value | Where to find it |
   |---|---|
   | `<stack>` | `name` in the game's `.doco-cd.yaml` |
   | `<exchange-folder>` | what the jobs mount at `/exchange`, in the game's compose file |
   | `<port>` | the port on 127.0.0.1 in Doco-CD's compose file |
   | `<licences>` | the licences you allow for mods, such as `MIT,Apache-2.0` |
   | `<offsite-store-ID>` | `id` in what `restic cat config --insecure-no-password -r <offsite-store>` shows |
   | `<pack>` | the pack's name, under which step 10 adds its set |
   | `<game-address>` | the address players type in Minecraft |

   To say how much memory the game gets on this Mac, add `--game-memory <amount>`, such as `--game-memory 6G`. Without it, Prism Launcher's own setting counts.

   On a Mac that won't play, leave out `--pack` and `--game-address`. You can set them later with `mcsctl config set`.

9. Run `mcsctl status`. You should see how the server is.
10. If you will play on this Mac, add the pack's set, which is a file on each Mac that plays:

    ```sh
    mcsctl add-set <pack> <set-file>
    ```

    You should see that `<pack>` now has a set for the server's Minecraft version. To make a set, see [Make a set for a pack](client-packs.md).

11. If you will play on this Mac, run `mcsctl launch`. You should see the game start and join the server. The first start can take some minutes, since Prism Launcher downloads the game then.

## The old Mac

`mcsctl install` also starts an hourly job that makes the offsite copy when one is due. Only one Mac should do that, so stop it on the old one:

```sh
launchctl bootout gui/$(id -u)/mcsctl.watch
rm ~/Library/LaunchAgents/mcsctl.watch.plist
```
