# Undo a release

Use this to go back to an earlier release, with the world as it was when that release
was last played. **Everything played since then is lost to the players.** To put an older
world back and keep the release that runs now, [restore a backup](restore.md) instead.

To go back one release:

```sh
mcsctl undo
```

To go further back, name the release. A made-up name changes nothing, and lists the ones
that you can go back to.

```sh
mcsctl undo <release>
```

When the undo is done, join and look at the world.

If the backups leave out Distant Horizons' files, the faraway view starts empty and fills in
again as people play. To keep the view you had, stop the game once more: hold it by step 3 of
[restore a backup](restore.md#restore-it), then [move the files over](restore.md#keep-the-faraway-view)
from `<LEVEL>-before-<undo-ID>`. Don't move them after an undo of a Minecraft upgrade.

When that folder can't give its files, or after such an undo, use
[the terrain backup](restore.md#from-the-terrain-backup). After an undone upgrade it fits only
if it was made before the upgrade. Without one that fits, let the view fill in.

## Delete the world it replaced

The undo keeps the newer world on the host until you delete it. **It made no backup of that
world**, so the last stretch of play is only in that folder. **Never put it back while the
older release runs:** nothing stops that release from opening it, and it can damage it.

Once the undo is done and you are sure that you don't need the folder, find it and delete it.
**Type the whole name, since `<LEVEL>` alone is the live world.**

```sh
ssh <ssh-name> 'ls -d <world-folder>/<LEVEL>-before-*'
ssh -t <ssh-name> sudo rm -r <world-folder>/<LEVEL>-before-<undo-ID>
```

[Names in the commands](README.md#names-in-the-commands) says where to find the values.
