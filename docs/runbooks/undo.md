# Undo a release

Use this to go back to an earlier release, with the world as it was when that release
was last played. What was played since then is lost to the players.

To go back one release:

```sh
mcsctl undo
```

To go further back, name the release:

```sh
mcsctl undo <release>
```

With a name that it can't go back to, it changes nothing and lists the releases that it
can. When it says that the undo is done, join and look at the world.

## Delete the world it replaced

The undo keeps the newer world on the host, and nothing deletes it for you. Once you are
sure that you don't need it, find its folder and delete it. **Type the whole name, since
`<LEVEL>` alone is the live world.**

```sh
ssh <ssh-name> ls <world-folder>
ssh -t <ssh-name> sudo rm -r <world-folder>/<LEVEL>-before-<undo-ID>
```

[Names in the commands](README.md#names-in-the-commands) says where to find the values.
