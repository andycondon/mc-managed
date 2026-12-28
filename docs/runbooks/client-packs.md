# Make a set for a pack

Use this when a pack has no set for the server's Minecraft version, when you want a new
pack, or before an upgrade. An agent picks the mods, you try them, and then you send the
set to everybody who plays the pack.

Do it on your own Mac, with [Claude Code](https://claude.com/claude-code) and a clone of
this repo. If another Mac said that the set is missing, yours may have it already. Then only
[send it](#send-it-to-another-mac).

## Make the set

1. Start `claude` in your clone of this repo, and ask for the set:

   ```text
   Use the propose-set skill to propose a set of the pack <pack> for Minecraft <minecraft-version>.
   ```

   For a new pack, also say that it is new and what you want in it. The reply says what is
   left out, what is most likely to fail, and where the set's file is.

2. Try the file for some minutes, which leaves your everyday game alone:

   ```sh
   mcplay <pack> --try <file>
   ```

   See that nothing crashes, and that the shaders and resource packs look right. When the
   server is on another version, try it in a single-player world.

3. If it isn't good, tell the agent what you saw and any message that you got. It reads the
   crash reports itself and gives you another file to try.

4. Add the file that was good, and play:

   ```sh
   mcplay add <pack> <file>
   mcplay <pack>
   ```

Before an upgrade, make, add and send the set first. Every Mac goes on using the old
version's set until the server moves. The release can pick newer versions than you tried, so
if the game fails after it, go back to step 3.

## Send it to another Mac

Your sets are in a folder that Finder hides. This opens it:

```sh
open ~/Library/Application\ Support/mcplay/packs/<pack>
```

Send the file that is named for the Minecraft version. On the other Mac, quit the game, then
run `mcplay add <pack> <file>` and `mcplay <pack>`. If that Mac isn't set up yet, also send
the pack's name and the server's address, and the page
[Set up a Mac that only plays](setup-play-only-mac.md).

A set can come with settings, such as which shader is on. They reach only a Mac that has
never played the pack. On the others, change them in the game.
