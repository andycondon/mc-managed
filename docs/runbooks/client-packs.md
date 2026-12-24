# Make a set for a pack

Use this when `mcsctl launch` says that a pack has no set for the server's
Minecraft version, or that there is no such pack. An agent gives you the set as a
file. You try it, add it to your Mac and send it to the other Macs that play the
pack.

Follow it on your own Mac, also when a Mac that only plays showed the message.
It needs a clone of this repo, [Claude Code](https://claude.com/claude-code),
Prism Launcher signed in, and `mcsctl` [set up](setup-mac.md).

When another Mac showed the message, your own Mac may already have the set, so
look for it first. When the message says that there is no such pack, it gives no
version: use the server's as `<minecraft-version>`. In Terminal:

```sh
ls ~/Library/Application\ Support/mcsctl/packs/<pack>/<minecraft-version>.json
```

If you see the file's path, make nothing: go straight to
[Send it to the other Macs](#send-it-to-the-other-macs), with that file as
`<file>`. If you see "No such file or directory", make the set.

The placeholders:

- `<pack>`: the pack's name.
- `<minecraft-version>`: a version such as 1.21.11.
- `<repo-clone>`: your clone of this repo.
- `<file>`: the path of the set's file, as the agent's reply gives it. For a set
  that your Mac already has, it is
  `~/Library/Application\ Support/mcsctl/packs/<pack>/<minecraft-version>.json`,
  written just so, with the `\` before the space.
- `<set-file>`: the path of the set's file as it arrived on another Mac.

What a set holds is in [packs and sets](../design/launch.md#packs-and-sets). How
the agent picks one is in the
[propose-set skill](../../.claude/skills/propose-set/SKILL.md). For a message of
`mcsctl`'s own, see [troubleshooting](troubleshooting.md).

## Make the set

1. Take `<pack>` and `<minecraft-version>` from the message. You should have both.

   If the message says that there is no such pack, check the name first. The
   message may suggest the one you meant. If the pack really is new, you decide
   what it should have. The message gives no version, so ask for the server's.

2. Start Claude in your clone of this repo:

   ```sh
   cd <repo-clone>
   claude
   ```

   You should see Claude's prompt.

3. Ask for the set, with the `propose-set` skill. Paste this:

   ```text
   Use the propose-set skill to propose a set of the pack <pack> for Minecraft <minecraft-version>.
   ```

   For a new pack, paste this instead, and say what it should have:

   ```text
   Use the propose-set skill to propose a set for a new pack, <pack>, for the server's Minecraft version. It should have: <what you want in it>.
   ```

   You should get a reply that gives the set's file and the command to try it.

4. Read in the reply what is left out, the weakest pairings and the
   [starting settings](#starting-settings). You should know what the set lacks,
   what is most likely to fail, and what a new game starts with.

5. Quit the pack's game, and try the file with the command in the reply. It has
   this form:

   ```sh
   mcsctl launch <pack> --try <file>
   ```

   You should see "Trying the set of" the pack, and the game starting. It joins
   the server when the set and the server are on the same Minecraft version. A
   good try has no crash after some minutes of play, and the mods, shaders and
   resource packs look and work as they should. A try
   [leaves your everyday game alone](../design/launch.md#trying-a-set-from-a-file).

   If it isn't good, see [When the try fails](#when-the-try-fails).

6. Only after a good try, quit the game and add the same file that you tried:

   ```sh
   mcsctl add-set <pack> <file>
   ```

   You should see that the pack has a set for that version, or that its set for
   that version was replaced.

7. Start the game:

   ```sh
   mcsctl launch <pack>
   ```

   You should see the game start with the new set and join the server.

Then [send it to the other Macs](#send-it-to-the-other-macs).

## Starting settings

A set can carry settings that a game on a Mac needs from its first start, such as
a shader to select. The agent's reply says which ones the set has and why.
`mcsctl launch` writes them once, when it makes the pack's instance. From then on
they are the player's.

So a Mac that already has the instance gets none of them, also after you add a
newer set. Change such a setting there in the game. A try that copies your
everyday game keeps your settings too, so it doesn't test the ones in the set.
Only a try or a launch on a Mac without the pack's everyday instance does.

A Mac whose `mcsctl` is older than starting settings refuses a set that has them,
with "unknown field". Update `mcsctl` there.

## Send it to the other Macs

A set that you add stays on that Mac. Do this for each other Mac that plays the
pack. For a Mac that isn't set up yet, follow
[Set up a Mac that only plays](setup-play-only-mac.md) instead.

1. On your own Mac, show the file that you added in Finder:

   ```sh
   open -R <file>
   ```

   You should see the file selected in a Finder window. Copy it to the Downloads
   folder of the other Mac, by AirDrop or a USB drive.

2. On that Mac, quit the pack's game, and add the file:

   ```sh
   mcsctl add-set <pack> <set-file>
   ```

   For `<set-file>`, you can drag the file from Finder into the Terminal window.
   You should see that the pack has a set for that version, or that its set for
   that version was replaced.

3. On that Mac, start the game:

   ```sh
   mcsctl launch <pack>
   ```

   You should see the game start and join the server.

## When the try fails

This is for a try that doesn't start, crashes or looks wrong. `mcsctl` may give a
message of its own. When it is about something else, such as your Mac, Prism
Launcher, the network, a game already running, or an `mcsctl` that
needs updating, look it up in [troubleshooting](troubleshooting.md) first.

When the message is about the proposed set itself, don't fix or add the set.
Give the message to the agent with the steps below. Such a message says that the
set can't be used, that a file of the set can't be had or trusted, or that the
set takes the server's version of a mod that the server gives no version of. A
file that can't be had may only mean that Modrinth didn't answer, so for a file,
run the same try once more first.

1. Neither add nor send the set. You should still have its file, as it was.
2. Quit the game. Tell the agent, in the same session or a new one:

   ```text
   Use the propose-set skill. The try of the pack <pack> with the file <file> failed. What happened: <what you saw>. The message: <any message>.
   ```

   The agent reads the crash reports itself, and proposes the next option. You
   should get a reply that gives a new file.
3. Try the file it gives next in the same way, by step 5 of
   [Make the set](#make-the-set). Go on until a try is good. Then carry on where
   you were: from step 6 of [Make the set](#make-the-set), or from step 3 of
   [Before a release](#before-a-release).

## Before a release

This is for when `mcsctl release` warned that a pack has no set for the new
Minecraft version, and the game isn't held.

When the warning says that the game is held, don't answer no: the game would
stay down, and `mcsctl launch` would only start the game as the last launch left
it, which can't join. Answer `y`, so that the release finishes. You should see the
release done, and the game up. Then make the sets, by [Make the set](#make-the-set).

1. Answer no, so the server stays on the old version. You should see that nothing
   was changed.
2. Make the set for the new version by steps 1 to 5 of
   [Make the set](#make-the-set), with `<pack>` and the new version from the
   warning. The try doesn't join the server, so try the set in a single-player
   world. You should see the world load and play well.
3. After a good try, quit the game and add the file:

   ```sh
   mcsctl add-set <pack> <file>
   ```

   You should see that the pack has a set for the new version. Until you release,
   `mcsctl launch` keeps to the old version's set.
4. [Send it to the other Macs](#send-it-to-the-other-macs). Until the release, a
   launch there uses the old version's set too.
5. Then [release](release.md). You should see the release done, and the game up.

The release can pick newer versions than you tried. If the game fails after the
release, the set that you added is the one that failed. Tell the agent by step 2
of [When the try fails](#when-the-try-fails), and say that the added set failed in
your everyday game after the release, not in a try. You should get a new file.
Try it, add it and send it the same way, from step 5 of
[Make the set](#make-the-set). It replaces the set.
