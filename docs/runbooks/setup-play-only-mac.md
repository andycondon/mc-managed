# Set up a Mac that only plays

Use this to play on a friend's Minecraft server from your own Mac.

Ask the server's owner for the pack's file, the pack's name, such as `cosy`, and the server's
address, such as `play.example.com`. The pack is the mods, shaders and resource packs that you
play with. You also need the Microsoft account that you play Minecraft with.

## Set it up

1. Open Terminal, the app where you type commands: press Command and Space, type `Terminal`
   and press Return. Paste this line and press Return:

   ```sh
   curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/install-mcplay.sh | sh
   ```

   If it says that a folder isn't on your PATH, do what it says there, and open a new
   Terminal window.

2. Download Prism Launcher, which runs the game, from
   [prismlauncher.org](https://prismlauncher.org), and drag it into Applications. Open it, let
   it download Java if it asks, and sign in with your Microsoft account. Then quit it.

3. Add the pack's file. Type `mcplay add`, the pack's name and a space, then drag the file from
   Finder into the Terminal window and press Return. The line looks like this:

   ```sh
   mcplay add cosy /Users/you/Downloads/1.21.11.json
   ```

4. Type `mcplay`, and give the server's address when it asks. The first start takes some
   minutes. You are done when the game opens and joins the server.

From now on, open Terminal and type `mcplay` to play.

## Change something later

- **The server moves to a new Minecraft version:** `mcplay` says that your pack has no set for
  it. Ask the owner for the new file, and add it as in step 3.
- **The address was wrong or has changed:** type
  `mcplay config set game-address play.example.com`, with the right address.
- **The game needs more memory:** type `mcplay config set game-memory 6G`, with your own number.

## If mcplay can't read the game's files

When `mcplay` still says, after a second try, that its record or one of Prism Launcher's files
can't be read or used, quit Prism Launcher. Then rename the folder in the message whose name
starts with `mcplay-`. **Don't delete it, because your single-player
worlds are in it.** The next `mcplay` makes a new one. Quit the game, then copy `saves` and
`options.txt` from the `minecraft` or `.minecraft` folder in the old one to the same place in
the new one.
