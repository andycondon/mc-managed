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

For anything that goes wrong, see [troubleshooting](troubleshooting.md).

## Set it up

1. On the player's Mac, open Terminal and paste the line under
   [Play on a server](../../README.md#play-on-a-server) in the README:

   ```sh
   curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcplay.sh | sh
   ```

   You should see that it installed `mcplay`, and in which folder. If it also
   says that the folder isn't on your PATH, it prints a line and names the file
   to add it to, which is `~/.zprofile` on a Mac as it comes. This puts the line
   at the end of that file:

   ```sh
   echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zprofile
   ```

   If it named another file, put that file's name in place of `~/.zprofile`.
   Then open a new Terminal window and run `mcplay --version`. You should see a
   version.

2. Install Prism Launcher: download it from
   [prismlauncher.org](https://prismlauncher.org) and drag it into Applications.
   It needs no Homebrew. Open it. If it asks about Java, let it download and
   manage Java itself. The player signs in to Microsoft in it with their own
   Microsoft account. You should see that account in Prism Launcher. Then quit
   Prism Launcher.

3. On your own Mac, get the pack's file. It is
   `~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json`.
   Finder hides that Library folder, so open the pack's folder from Terminal:

   ```sh
   open ~/Library/Application\ Support/mcplay/packs/<pack>
   ```

   You should see the file in a Finder window. Send the file to the Downloads
   folder of the player's Mac, by AirDrop or a USB drive. If your Mac has no
   such file, make the set first: see
   [Make a set for a pack](client-packs.md).

4. On the player's Mac, add the file:

   ```sh
   mcplay add <pack> <set-file>
   ```

   For `<set-file>`, you can drag the file from Finder into the Terminal window.
   You should see that `<pack>` now has a set for the server's Minecraft version,
   and that `mcplay` alone now starts `<pack>`.

5. Start the game. This first time, the server has to be up: a pack that was never
   started on this Mac can't start without the server's answer.

   ```sh
   mcplay
   ```

   This first time, it asks for the server's address: type `<game-address>`. You
   should see the game start and join the server. The first start can take some
   minutes, since Prism Launcher downloads the game then. This is the command the
   player runs from now on.

   If you mistyped the address, run
   `mcplay config set game-address <game-address>`, then `mcplay` again. To say
   how much memory the game gets on this Mac, you can also run
   `mcplay config set game-memory <amount>`, such as
   `mcplay config set game-memory 6G`. Without it, Prism Launcher's own setting
   counts.

## Check what is on the Mac

Do these on the player's Mac.

1. Run `mcplay config`. You should see `pack`, the pack you added,
   `game-address`, the address you typed, and `game-memory` as you set it or
   `(not set)`. `mcplay` has no other setting: it holds no name to reach the host
   by, and no clone of the infra repo.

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

4. Look for `mcsctl`, the program that runs the server:

   ```sh
   which mcsctl
   ```

   You should see that it is not found: the line you pasted installs only `mcplay`.

5. Look for what only the owner's Mac has:

   ```sh
   ls ~/Library/LaunchAgents/mcsctl.watch.plist
   ls ~/Library/Application\ Support/mcsctl/doco-cd-api-key
   ls ~/Library/Application\ Support/sops/age/keys.txt
   ```

   For each, you should see "No such file or directory": the Mac has no hourly
   job, no Doco-CD key and no age key.

## When the server moves to a new Minecraft version

This Mac then needs the pack's file for that version added. Until it is,
`mcplay` says that it has no set to use. The owner makes the set, if it
isn't made yet: see [Make a set for a pack](client-packs.md). Then get the new
version's file from your own Mac and send it, as in step 3 above, and on the
player's Mac add it:

```sh
mcplay add <pack> <set-file>
```

You should see that `<pack>` now has a set for the new version. The set for the
older version stays on the Mac.
