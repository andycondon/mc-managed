# Using the runbooks

Each page here is for one job. This one has what they share.

## Names in the commands

`mcsctl config` shows the values of `<ssh-name>`, `<stack>`, `<infra-clone>`,
`<offsite-store>` and `<terrain-offsite-store>`, and of `<compose-file>`, which is a path inside
the clone. The compose file has the rest:

- `<world-folder>` is the folder on the host that is mounted at `/data`.
- `<LEVEL>` is the world's own folder in it, the value of `LEVEL`.
- `<store-folder>` is the folder on the host that the `backup` job mounts at `/backups`.
- `<terrain-store-folder>` is the folder on the host that the `backup-terrain` job mounts at
  `/backups`.
- `<terrain-store-ID>` is the value of `MCS_TERRAIN_STORE_ID`.

## When something fails

The message says what went wrong and what to do about it. Once that is put right, run the
same command again. That is safe for every `mcsctl` and `mcplay` command,
and a release or an undo carries on from where it stopped. The one exception is a release that
says to look at the world or to put it back:
[do that first](stuck-hold.md#look-at-the-world-first).

`mcsctl status` says whether the game is held, which means kept stopped on purpose. Only
the command that holds it can go ahead then. Read [a stuck hold](stuck-hold.md) before you
start the game yourself.

When the message isn't enough, look in the log:

- For a backup, a release's backup or an undo, run `journalctl -n 50 -t mcs-guard` on
  the host.
- For Doco-CD, which applies the infra repo's commits and starts those jobs, run
  `sudo docker compose -p doco-cd logs --tail 100` on the host.
- For the hourly offsite copy, read `~/Library/Application Support/mcsctl/watch.log`
  on the Mac that makes it.
- For the game, see [a game that keeps crashing](crashing-game.md).
