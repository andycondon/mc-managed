# Set up a Mac that only plays

Use this to play on a friend's Minecraft server from your own Mac. Once it is set
up, you type `mcplay` to start the game with the right mods and join the server.

Before you start, ask the server's owner for three things:

- **The pack's file.** A pack is the mods, shaders and resource packs that you play
  with. Save the file in your Downloads folder.
- **The pack's name**, such as `cosy`.
- **The server's address**, such as `play.example.com`.

You also need the Microsoft account that you play Minecraft with.

## Set it up

1. Open Terminal, the app where you type commands: press Command and Space, type
   `Terminal` and press Return. Paste this line into its window and press Return:

   ```sh
   curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcplay.sh | sh
   ```

   You should see `Installed mcplay in` and a folder. If it couldn't install
   `mcplay`, it says why. For a failed download, paste the line again.

   If it also says that the folder isn't on your PATH, Terminal can't find
   `mcplay` yet. Paste this line too:

   ```sh
   echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zprofile
   ```

   If the message named another file, put that in place of `~/.zprofile`.

   Then open a new Terminal window and type `mcplay --version`. You should see a
   version.

2. Download Prism Launcher, the app that runs the game, from
   [prismlauncher.org](https://prismlauncher.org), and drag it into Applications.
   Open it. If it asks about Java, let it download Java itself. Sign in with your
   Microsoft account. You should see your account in Prism Launcher. Then quit it.

3. Add the pack's file. In Terminal, type `mcplay add`, the pack's name and a
   space. Then drag the file from Finder into the Terminal window, and press
   Return. The line looks like this:

   ```sh
   mcplay add cosy /Users/you/Downloads/1.21.11.json
   ```

   You should see this, with your pack's name and its Minecraft version:

   ```text
   cosy now has a set for Minecraft 1.21.11.
   `mcplay` alone now starts cosy.
   ```

   A set is what the file holds: the pack for one version of Minecraft.

4. Start the game. The server has to be up this first time.

   ```sh
   mcplay
   ```

   Type the server's address when it asks. The first start can take some minutes,
   while the game downloads. You should see the game open and join the server.

   If it says that the server doesn't answer, ask the owner whether it is up. If
   you mistyped the address, correct it like this, then type `mcplay` again:

   ```sh
   mcplay config set game-address play.example.com
   ```

Look up any other message in [troubleshooting](troubleshooting.md), or send it to
the owner.

## Play from now on

Open Terminal and type `mcplay`. If the server is down, the game still opens, but
can't join.

To set how much memory the game may use, type `mcplay config set game-memory 6G`,
with your own number. Until you do, Prism Launcher's own setting counts.

## When the server moves to a new Minecraft version

`mcplay` then says that your pack has no set for the new version, and doesn't
start the game. Ask the owner for the pack's new file, and add it as in step 3
above. You should see that the pack now has a set for the new version. Then type
`mcplay`.

## For the server's owner

Send your friend the pack's file, its name and the server's address. Give an
address that works from outside your home, unless they play there. The file is
named for the server's Minecraft version, such as `1.21.11.json`. Finder hides the
Library folder that it is in, so open the pack's folder from Terminal on your Mac:

```sh
open ~/Library/Application\ Support/mcplay/packs/<pack>
```

You should see the file in a Finder window. If it isn't there,
[make the set](client-packs.md) first. Before you upgrade the server, send the
file for the new version.

Your friend's Mac gets no key to the host, no copy of the infra repo and no
`mcsctl`.
