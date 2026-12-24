# Undo a release

Use this to go back to an earlier release, with the world as it was before the
release that followed it.

**Everything played since that backup is lost.**

`<release>` is a release's name, such as 1.21.11-20261201-1200. `<world-folder>`
is the folder on the host that the compose file mounts at `/data`, and `<LEVEL>`
is the world's folder in it, `LEVEL` in the compose file. For anything that goes
wrong, see [troubleshooting](troubleshooting.md).

## One release back

1. Run:

   ```sh
   mcsctl undo
   ```

   You should see "This undo takes <name> back from the release <release> to the
   release <release>.", when the backup was made, and then "Go ahead, and lose
   what was played since then? The game stops for it. [y/N]".

2. Check both releases and the time, and answer `y`. Any other answer changes
   nothing.
3. Wait. You should see "The undo is done: the release <release> is back with its
   world, and the game is up."

## Further back

Name the release to go back to:

```sh
mcsctl undo <release>
```

It shows the same question, and names the releases it goes back past that have no
protected backup. If the release you name has no protected backup, it says which
releases have one, and changes nothing.

## The server's description

The undo also writes the second line of the server's description, `MOTD` in the
compose file, with the versions of the release it goes back to. The first line
stays as it is now, not as it was at that release.

## Finish an interrupted undo

1. Run the same command again. `mcsctl undo` alone finishes it too. If the
   message said to, run `git pull` in the infra repo's clone first.
2. You should see "Finishing the undo to the release <release>, which you said
   yes to before." It doesn't ask again.

Don't lift the hold by hand until the undo is finished: see
[a stuck hold](stuck-hold.md).

## The world it replaced

The undo keeps the world it replaced beside the world, as
`<world-folder>/<LEVEL>-before-<undo ID>`. It stays until you delete it by hand.
Once you are sure you don't need it:

```sh
ssh <ssh-name> ls <world-folder>
ssh -t <ssh-name> sudo rm -r <world-folder>/<LEVEL>-before-<undo ID>
```

Here `<ssh-name>` is the name ssh reaches the host by, and `<undo ID>` is as the
listing shows it, such as undo-20261201-120000.
