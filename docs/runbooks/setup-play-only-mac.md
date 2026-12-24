# Set up a Mac that only plays

Use this to set up a player's Mac, so that it starts the game and joins a server
that already works. To run the server from another Mac of your own, see
[Set up a Mac](setup-mac.md) instead. This Mac gets no git, no copy of the infra
repo and no key to it.

You need a server that works, and the file of a pack's set for the server's
Minecraft version. To make a set, see [Make a set for a pack](client-packs.md).

The owner follows these steps, in the macOS account of the person who plays.
Where a step says "your own Mac", it means the owner's.

The placeholders:

- `<pack>`: the name of the pack this Mac plays with.
- `<set-file>`: the file of that pack's set for the server's Minecraft version,
  as it arrived on the player's Mac, with its path, such as
  `~/Downloads/<minecraft-version>.json`.
- `<minecraft-version>`: the server's Minecraft version, such as 1.21.11.
- `<game-address>`: the address players type in Minecraft.
- `<chip>`: `arm64` for a Mac with an Apple chip, `amd64` for one with an Intel
  chip.

For anything that goes wrong, see [troubleshooting](troubleshooting.md).

## Set it up

1. Install Prism Launcher: download it from
   [prismlauncher.org](https://prismlauncher.org) and drag it into Applications.
   It needs no Homebrew. Open it. If it asks about Java, let it download and
   manage Java itself. The player signs in to Microsoft in it with their own
   Microsoft account. You should see that account in Prism Launcher. Then quit
   Prism Launcher.

2. Find the player's Mac's chip. In Terminal on that Mac:

   ```sh
   uname -m
   ```

   `arm64` means `<chip>` is `arm64`, and `x86_64` means it is `amd64`.

3. On your own Mac, from a clone of this repo, build `mcsctl` for that chip:

   ```sh
   GOARCH=<chip> make build DIST=dist/play
   ```

   You should see `mcsctl` in `dist/play`. Copy that one file to the Downloads
   folder of the player's Mac, by AirDrop or a USB drive. No Go and no clone of
   this repo go on that Mac.

4. On the player's Mac, put it in a folder on the PATH, and let macOS run it:

   ```sh
   mkdir -p ~/bin
   mv ~/Downloads/mcsctl ~/bin/
   chmod +x ~/bin/mcsctl
   xattr -c ~/bin/mcsctl
   echo 'export PATH="$HOME/bin:$PATH"' >> ~/.zprofile
   ```

   `xattr -c` takes away the mark that makes macOS refuse a copied program. Open
   a new Terminal window and run `which mcsctl`. You should see its path in
   `bin`.

5. Set `mcsctl` up:

   ```sh
   mcsctl install --play-only --pack <pack> --game-address <game-address>
   ```

   | Value | Where to find it |
   |---|---|
   | `<pack>` | the pack's name, under which step 7 adds its set |
   | `<game-address>` | the address players type in Minecraft |

   To say how much memory the game gets on this Mac, add `--game-memory <amount>`,
   such as `--game-memory 6G`. Without it, Prism Launcher's own setting counts.

   You should see where the config is, and "This Mac is set up only to play".

6. On your own Mac, get the pack's file. It is
   `~/Library/Application Support/mcsctl/packs/<pack>/<minecraft-version>.json`.
   Finder hides that Library folder, so open the pack's folder from Terminal:

   ```sh
   open ~/Library/Application\ Support/mcsctl/packs/<pack>
   ```

   You should see the file in a Finder window. Copy it to the Downloads folder of
   the player's Mac, the way you sent `mcsctl`. If your Mac has no such file, make
   the set first: see [Make a set for a pack](client-packs.md).

7. On the player's Mac, add the file:

   ```sh
   mcsctl add-set <pack> <set-file>
   ```

   For `<set-file>`, you can drag the file from Finder into the Terminal window.
   You should see that `<pack>` now has a set for the server's Minecraft version.

8. Start the game. This first time, the server has to be up: a pack that was never
   started on this Mac can't start without the server's answer.

   ```sh
   mcsctl launch
   ```

   You should see the game start and join the server. The first start can take
   some minutes, since Prism Launcher downloads the game then. This is the
   command the player runs from now on.

## Check what is on the Mac

Do these on the player's Mac.

1. Run `mcsctl config`. You should see `play-only` as `true`, and `ssh-name` and
   `infra-clone` as `(not set)`: the Mac has no name to reach the host by, and no
   clone of the infra repo.

2. Look for git:

   ```sh
   xcode-select -p
   ```

   You should see an error that there is no active developer directory: Apple's
   command line tools, which bring git, aren't there. If you see a folder, the
   player had them before. This runbook put no git there.

3. Look for an ssh key:

   ```sh
   ls ~/.ssh
   ```

   You should see "No such file or directory". Without a key, the Mac has no ssh
   access to the host and no key to the infra repo. If there are files, they are
   the player's own from before: this runbook put none there.

4. Look for what only the owner's Mac has:

   ```sh
   ls ~/Library/LaunchAgents/mcsctl.watch.plist
   ls ~/Library/Application\ Support/mcsctl/doco-cd-api-key
   ls ~/Library/Application\ Support/sops/age/keys.txt
   ```

   For each, you should see "No such file or directory": the Mac has no hourly
   job, no Doco-CD key and no age key.

## When the server moves to a new Minecraft version

This Mac then needs the pack's file for that version added. Until it is,
`mcsctl launch` says that it has no set to use. The owner makes the set, if it
isn't made yet: see [Make a set for a pack](client-packs.md). Then get the new
version's file from your own Mac and send it, as in step 6 above, and on the
player's Mac add it:

```sh
mcsctl add-set <pack> <set-file>
```

You should see that `<pack>` now has a set for the new version. The set for the
older version stays on the Mac.
