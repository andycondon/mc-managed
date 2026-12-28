# Launch

[↑ Summary](README.md) · [← mcsctl](mcsctl.md)

`mcplay` brings a player's game in line with the server and starts it, which this page calls a launch. It asks the game what the server runs, puts the mods, shaders and resource packs of a pack, at those versions, in an instance of Prism Launcher, starts the game and joins the server.

It is for anyone who plays, on any Mac that plays. It needs a [set of the pack](#packs-and-sets) on the Mac, and the server's game address, which `mcplay` asks for when it isn't among its [settings](#settings). It needs Prism Launcher installed, opened once and signed in. It reaches Modrinth and the game, and GitHub for an [update](#updating) only, which each launch looks for, and uses neither ssh to the host nor Doco-CD's API. Prism Launcher signs in to Microsoft, and `mcplay` never handles the account.

## Commands

| Command | What it does |
|---|---|
| `mcplay [<pack>]` | brings the pack's game in line with the server, starts it and joins the server: [a launch](#what-a-launch-does) |
| `mcplay [<pack>] --try <file>` | [tries the set in a file](#trying-a-set-from-a-file) |
| `mcplay add <pack> <file>` | adds a set's file to a pack on this Mac |
| `mcplay config` | shows the settings |
| `mcplay config set <key> <value>` | changes a [setting](#settings) |
| `mcplay update` | brings `mcplay` to the newest version: [updating](#updating) |

`mcplay --version` prints the version. `--help` shows the help, and after a command, as in `mcplay <command> --help`, it shows that command's arguments and flags.

## Packs and sets

A pack is a named choice of mods, shaders and resource packs, and of the settings a new game starts with. It has one set for each Minecraft version. A set is a file, and each Mac keeps its own as `~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json`. A pack is nothing more than its name and its sets, so adding the first set under a new name makes the pack. A name can't be empty, start or end with a space, start with `-` or `.`, or hold a `/` or a control character. It also can't be `add`, `config` or `update`, since `mcplay` has a command of that name.

`mcplay add <pack> <file>` adds a set: it keeps a copy of the file as the pack's set for the Minecraft version written in it. It replaces the pack's set for that version, and the sets for other versions stay. A file that breaks one of [the rules](#the-sets-file) changes nothing. When what breaks them is a newer format, a key or a kind of item that this `mcplay` doesn't know, `add` also says that the file may need a newer `mcplay`, and to run `mcplay update` and add it again. A pack name, or a Minecraft version, that differs from one there only in capitals changes nothing either. It needs no settings and no network. The first pack added on a Mac, while the `pack` setting isn't set, becomes that setting, so `mcplay` alone starts it, and `add` says so. A set added later leaves the setting alone. A `config.json` that can't be read stops `add` with nothing added. A set is shared by sending its file and adding it on each Mac.

The warning of a [release](mcsctl.md#release) goes by the packs on the owner's Mac, those that `mcplay` keeps there.

`mcplay [<pack>]` takes the pack named, or else the `pack` setting. The set it uses is the one for the Minecraft version the server runs. When there is no such pack or set, it stops and points at [`docs/runbooks/client-packs.md`](../runbooks/client-packs.md) in the mc-managed repo.

## The set's file

```json
{
  "format": 1,
  "body": {
    "minecraft": "1.21.11",
    "pickedAgainst": {
      "fabricLoader": "<loader-version>",
      "mods": { "<shared-mod>": "<version-id>" }
    },
    "javaArgs": ["-XX:+UseZGC"],
    "items": [
      { "kind": "mod", "project": "<shared-mod>", "version": "server" },
      { "kind": "shader", "project": "<shader>", "version": "<version-id>", "sha512": "<128 hex digits>", "fileName": "<shader>.zip" }
    ],
    "leftOut": [{ "project": "<mod>", "why": "it isn't out for Minecraft 1.21.11 yet" }],
    "startingSettings": [{ "path": "iris.properties", "text": "shaderPack=<shader>.zip\n" }]
  }
}
```

| Key | Holds |
|---|---|
| `format` | the format of the file, 1 |
| `body` | the set, in the keys below |
| `minecraft` | the Minecraft version |
| `pickedAgainst` | what the versions were picked to work with: `fabricLoader`, and in `mods` the version of each shared mod |
| `javaArgs` | the arguments for the game's Java |
| `items` | each mod, shader and resource pack: its `kind`, its `project` on Modrinth, its `version`, and the `sha512` and `fileName` of that version's file |
| `leftOut` | what the pack would have but this set doesn't: each one's `project` and `why` |
| `startingSettings` | the settings files a new game starts with: each one's `path` in the game's `config` folder and its `text`, the whole of the file |

In a set written by hand, `javaArgs`, `items`, `leftOut` and `startingSettings` may be left out, and so may `mods` in `pickedAgainst` when no item has the version `server`. Every other key is needed, except where the rules below say that an item has none. Give a mod the version `server` when the server runs it too, so that a launch takes the server's version of it.

A project and a version's ID come from Modrinth. A project's name is the last part of the address of its page there, as in `modrinth.com/mod/<name>`, and its project ID serves as well. A version's ID is the `Version ID` that the version's page shows, not its version number.

A file is refused when it breaks one of these rules:

- It is in format 1, and has no key that `mcplay` doesn't know.
- `minecraft` is the version in the name of a file in a `packs` folder. A file sent to a Mac can have any name, and `mcplay add` goes by the version in it.
- `pickedAgainst` says which Fabric loader the set was picked against.
- No Java argument is empty, sets the game's memory or picks its Java. Those are each Mac's own.
- Each item has a `kind` of `mod`, `shader` or `resource-pack`.
- A `project` is a name or an ID on Modrinth, and is listed once.
- A `version` is a version's ID on Modrinth, or `server`.
- An item with the version `server` is a mod, has no `sha512` or `fileName`, and has its version in `pickedAgainst.mods`.
- Every other item has a `sha512` of 128 digits and small letters `a` to `f`, and a `fileName`.
- A `fileName` is a plain file name: no folder, no `\`, no control character and no leading dot. No two items of a kind share one, whatever their capitals.
- Each thing left out has both a `project` and a `why`.
- A starting setting's `path` is a plain path inside the game's `config` folder, such as `iris.properties` or `<folder>/<file>`. It has `/` between its parts, no `/` at its start or end, no `\`, no control character and no part that starts with a dot, so no `..`. It is listed once, whatever its capitals.
- A starting setting's `text` isn't empty.

The `sha512` is the one Modrinth gives for the version's main file. That is the first file marked primary, or the first file when none is. Modrinth's API gives it at `https://api.modrinth.com/v2/version/<version-id>`: the answer lists the version's `files`, each with its name as `filename`, whether it is `primary`, and its hash as `sha512` under `hashes`. A launch takes the file of the version that has this hash, and saves it as `fileName`. A shader or resource pack keeps its `fileName` from set to set, since the game's settings go by it.

Starting settings are for what a new game needs to have changed before its first start, such as a shader to select or a kind of drawing that a Mac can't do. A file holds only what has to differ, where the mod fills in the rest. A launch writes them [when it makes an instance](#what-it-may-change) and never again, so a change to them in a later set doesn't reach a Mac that has the instance already.

## Where the versions come from

A launch asks the game at `game-address` what it runs, with the status request that Minecraft's own server list sends. It reads no infra repo and runs no git. The answer names the server's Minecraft version. The second line of the server's description can give the rest, as `mcs1:<fabric-version>:<version-id>.<version-id>`: the Fabric loader, and the ID of the Modrinth version of each mod the server runs. `mcsctl release` and `mcsctl undo` [write that line](host.md#the-release). The first line is the owner's, and a launch doesn't read it.

The set is the one on the Mac for that Minecraft version. A shared mod is an item with the version `server`, and a launch takes its version from those IDs. The record of the last launch in the instance says which of them is the mod's. For a mod where the record doesn't say, the launch asks Modrinth which project each of the server's versions belongs to, and matches it by the project's name or ID. Every other item has its own version in the set.

When the description has no such line, or one that can't be read, the launch warns, and takes the Fabric loader and each shared mod's version from the set's `pickedAgainst`. The warning says what can help if the game then can't join: a newer `mcplay` for a line in a form it doesn't know, and otherwise the server's owner, whose next release writes the line. When the game gives no answer, the launch warns, and starts the game as the last launch left it, with the server's address: it looks up no set, and changes nothing in the instance but the memory that `game-memory` sets. A game that is held, and a server that is down, give no answer.

## What a launch does

1. Looks for a new version of `mcplay`. When there is one, it [updates itself](#updating), and the new version does the launch from here.
2. Takes the pack named, or else the `pack` setting. When `game-address` isn't set, it asks for the address players type in Minecraft, and keeps the answer in `config.json`.
3. Asks the game at `game-address` what it runs.
4. Takes the pack's set on the Mac, says which set it uses, and what that set leaves out.
5. Takes the Fabric loader and each shared mod's version from the answer, or else from `pickedAgainst`.
6. Looks at the pack's instance, and works out which files are missing.
7. Gets each missing file from Modrinth, and checks it against its sha512, before it changes anything in the game.
8. Puts the new files in, removes the ones an earlier launch installed that the set no longer has, and sets the Minecraft version, its matching intermediary, the Fabric loader, the Java arguments and, with `game-memory` set, the memory. On another Minecraft version it also has Prism [choose the Java again](#what-it-may-change).
9. Has Prism Launcher start the instance's game and join the server at `game-address`.
10. Looks for the running game itself, since Prism's command reports success even when no game started.

The pack's everyday instance is the folder `mcplay-<pack>` among Prism's instances, shown there as `<pack>`. The first launch without `--try` makes it, with the set's starting settings in its `config` folder, before the game's first start. The instance is made whole or not at all: a first launch that stops before it is there leaves no instance, and the next one makes it, with the settings.

An instance with nothing to change is left alone, and a running game is never changed. When the Java arguments, the choice of Java or the amount of memory has to change while Prism Launcher is open, the launch asks for Prism to be quit and goes on once it has.

When the server doesn't answer, it does none of steps 4 to 8: it starts the game as the last launch left it, and still sets the memory when `game-memory` is set.

It stops, and says why, when:

- `config.json` can't be read or a setting has a value it can't take, no pack is named and `pack` isn't set, or `game-address` isn't set and nobody can type one.
- The server doesn't answer, and the pack was never launched on this Mac.
- The packs on the Mac can't be read, there is no such pack or no set for the server's Minecraft version, or the set's file is refused.
- The server's description gives the versions, but none of a shared mod of the set, or Modrinth can't say which mods the server has.
- Prism Launcher has no folder on the Mac, or its files are in a format `mcplay` doesn't know.
- The instance is one `mcplay` didn't make, its `mcplay.json` can't be read or is in a format `mcplay` doesn't know, its game is running, or a file of the player's is [in the way](#what-it-may-change).
- Two items would be the same file. A set can pass the file's rules and still do this: a shared mod has no `fileName` in the set, and takes its file's name from Modrinth, which can be another item's `fileName`.
- A file can't be had from Modrinth, or doesn't match its hash.
- Prism Launcher can't be opened.
- Prism Launcher closes without the game, or no game is running within 10 minutes.

A server that doesn't answer doesn't stop a pack that was launched on this Mac before: Minecraft says that it can't connect, or can't join.

A [try](#trying-a-set-from-a-file) stops for these too, with two exceptions. No answer from the server doesn't stop it, even for a pack that was never launched on the Mac. And it needs no pack or set on the Mac, since its set comes from the file.

## What it may change

Each instance holds `mcplay.json`, which lists the files a launch installed, each with its hash. A launch replaces or removes a file in the game's folder only when it is listed there and its hash is still the one listed.

- A file the player changed is theirs. When the set has a file of that name, the launch stops and names it, to be moved or renamed. When the set has dropped it, it stays.
- A file of the player's own with the name of one of the set's, but other content, stops the launch the same way.
- A file of the player's that is the same as the set's is used as it is. It isn't listed, so no launch removes it.
- Every other file of the player's stays, and so do their worlds.
- The set's starting settings are written only into an instance that is being made. They aren't listed in `mcplay.json`: from then on they are the player's, and no launch writes, changes or removes them, also when the set changes. An instance that is already there gets none.
- An instance in the folder `mcplay-<pack>` that `mcplay` didn't make isn't changed. The launch stops, to have its folder renamed or removed.
- The set's Java arguments replace the instance's. When the set has none, arguments the player chose stay, and those an earlier launch put there go.
- With `game-memory` set, the amount goes in Prism's own memory setting of every pack's instance. Without it, Prism's own is left alone, and an instance keeps what it has.
- Prism's own two files of the instance are `mmc-pack.json` and `instance.cfg`. When a launch updates an instance, it changes in them only the versions (Minecraft, its intermediary and the Fabric loader), the Java arguments, the memory and, as below, whether the instance has a Java of its own. A Minecraft or Fabric loader version that the player chose in Prism is set back to the launch's.
- Prism chooses the Java that a game needs, and then keeps the instance to that one, even on a Minecraft version that needs a newer one. So when a launch or a [try](#trying-a-set-from-a-file) moves an instance to another Minecraft version, it turns that setting off (`OverrideJavaLocation` in `instance.cfg`), and Prism chooses again at the start. It does this only for a Java that Prism found by itself or keeps in its own `java` folder. A Java that the player set stays, and Prism says so if the game can't run on it. `mcplay.json` holds the Minecraft version a launch set last. An instance whose record is from before that was kept has its Java chosen again once, since it may have been moved already.

A launch that stops before it changes the game leaves it as it was. One that fails partway says that the game is only partly updated: launch again to finish it.

## Trying a set from a file

`mcplay [<pack>] --try <file>` tries the set in a file, for the pack named or else the `pack` setting. The file can have any name, and nothing is added to the Mac's [packs](#packs-and-sets). It is read again at each try, and one that is missing or breaks [a rule](#the-sets-file) stops the try.

A try asks the game at `game-address` what it runs, as a launch does. When the server is on the set's Minecraft version, the try takes the Fabric loader and each shared mod's version from the server's answer, or from the set's `pickedAgainst` with a warning when the answer gives none, and joins the server. On another Minecraft version, or when the server doesn't answer, as while the game is held, it takes `pickedAgainst`, doesn't join the server and says why. On another version, it also says that the set can be tried in a single-player world.

A try runs in the folder `try-mcplay-<pack>`, shown in Prism as `<pack> (try)`. The first try makes it as a copy of the everyday instance, or from the set alone when there is none. One made from the set alone gets the set's starting settings. A copy keeps the settings of the everyday instance, and gets none from the set. The first try stops when the everyday game is running, or starts during the copy, and asks for it to be quit. The copy has Prism's own setting to join a server on launch turned off. Later tries keep it, with the worlds made in it. Deleting it in Prism Launcher makes the next try copy the everyday instance afresh. A try doesn't change the everyday instance, and `mcplay` without `--try` starts that one.

A try doesn't keep the set for a launch. `mcplay add <pack> <file>` on each Mac does, with the same file.

## Settings

`mcplay config` shows the settings, and `mcplay config set <key> <value>` changes one.

| Setting | What it is | Default | May be |
|---|---|---|---|
| `pack` | the pack to start when none is named | none | a [pack's name](#packs-and-sets) |
| `game-address` | the server that is asked what it runs, and that the game joins, as a player types it in Minecraft | none | a host name, an IPv4 address or an IPv6 address in brackets, each with or without a port |
| `game-memory` | how much memory the game may use | none | `1G` to `64G`, written like `6G` or `6144M` |

While `game-address` isn't set, a launch that knows its pack asks for it, a [try](#trying-a-set-from-a-file) too, and keeps the answer. Space around the answer doesn't count. One the setting can't take isn't kept: the launch says what is wrong with it, and asks again. It stops where nobody can type one, as when its input isn't a terminal, and when the answers end. `mcplay config set game-address <address>` changes an address that was typed.

While `pack` isn't set, [adding the first pack](#packs-and-sets) gives it that pack's name.

The game's memory is Prism Launcher's own memory setting of the instance. `game-memory` is written into it. Without `game-memory`, whatever Prism has there counts.

## Where it keeps things

Every place `mcplay` keeps something on a Mac:

| Place | What is there |
|---|---|
| `~/Library/Application Support/mcplay/config.json` | the [settings](#settings) |
| `~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json` | a [set of a pack](#packs-and-sets) |
| `mcplay-<pack>`, among Prism Launcher's instances | the pack's everyday game |
| `try-mcplay-<pack>`, among Prism Launcher's instances | the game a [try](#trying-a-set-from-a-file) runs |
| `mcplay.json`, in each of those instances | the record of [what a launch installed](#what-it-may-change) |

## Updating

`mcplay update` brings this copy to the newest release of `mc-managed`, which it gets from the project's releases on GitHub. It says which version it went from and to, or that it is already the newest. The download is checked against the release's checksums before it is put in place, and an update that fails leaves the program as it was. It needs no settings.

A launch, a [try](#trying-a-set-from-a-file) too, updates `mcplay` first, before it reads a setting or asks for anything. It looks for a new version for at most 3 seconds. When one is out, it downloads it within 30 seconds, checks it, says which version it went from and to, and goes on in the new one, with nothing to run again. With no new version, it says nothing.

No failure here stops the game:

- When the look fails or takes too long, the launch says so in one line and goes on with the version it has. So a Mac that can't reach GitHub still plays.
- A download that fails or takes too long is a warning, and the program is as it was. The next launch tries again, and `mcplay update` allows a slow download more time.
- When the new version is in place and can't be started, the launch warns and goes on with the old one.

One launch updates at most once. `mcplay add` and `mcplay config` don't look for a new version.

`mcplay` updates only itself, so `mcsctl` is updated with its own command. A copy built from the code by hand isn't updated: a launch leaves it alone without a word, and `mcplay update` prints the line that installs the released one.

## A Mac that only plays

A Mac that only plays, such as a player's, has no `mcsctl`. It has:

- `mcplay`, which takes its `pack` setting from the first set added and asks for `game-address` at the first launch.
- Prism Launcher, opened once and signed in.
- The pack's set, added with `mcplay add <pack> <file>`.
- A way to reach Modrinth and the game.

It needs no git, no key and no infra repo. The steps are in [Set up a Mac that only plays](../runbooks/setup-play-only-mac.md).

---

[↑ Back to the summary](README.md)
