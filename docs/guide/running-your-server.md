# Running your server

Once [set up](../runbooks/setup-server.md), your server backs itself up every night, and your Mac copies the backups elsewhere. [The whole system](../design/README.md) says how it works.

To back it up yourself, run `mcsctl backup`, for which the game stops. The daily limit keeps one ordinary backup for each day, so a second one on the same day replaces the first. A backup taken for a release is kept separately, for as long as it is protected.

## See how it's doing

Run `mcsctl status` on your Mac. This healthy one is from `mcsctl`'s tests:

```text
How Block Party is, at Dec 22, 2026 16:30:
  game                up
  world               Minecraft 1.21.11
  last backup         Dec 21, 2026 22:30
  last offsite copy   Dec 21, 2026 09:30
  free disk           412.3 GB
```

**Check the line above the table.** If it says "The last report is from …", the table is old, and the server may be down. The lines above say why. Below the table, "Needs attention" lists what a report found wrong.

**Nothing sends you an alert,** so look regularly. Players who join see the dates of the last backup and offsite copy, but not every problem with them. Watch the free disk yourself: nothing warns you until a job refuses for lack of room. If the server loses backups, only `mcsctl watch` and its log [say so](../runbooks/backup-store.md#the-hosts-store-has-lost-backups).

## What the warnings ask of you

**Before a terrain backup runs, by hand or on its monthly schedule, look at the faraway view in the game.** A good run removes the backup before it. If the view is gone or has started again, that may be your only copy of the old one: don't start the job, and [put the view back](../runbooks/restore.md#from-the-terrain-backup) before the next monthly run.

| It says | What to do |
| --- | --- |
| "the game is down", or "still starting, or stuck" | A game that is starting can show either, so look again after a few minutes. If it stays that way, see [a game that keeps crashing](../runbooks/crashing-game.md). |
| "the game is held" | It is kept stopped for an upgrade or undo. Let a running one end. Otherwise see [a stuck hold](../runbooks/stuck-hold.md). |
| "the newest backup is too old" | Run `mcsctl backup`. The game stops for it. |
| "the newest offsite copy is too old" | On the Mac that makes the copies, run `mcsctl watch`. It makes a copy if one is due, or says why it can't. |
| "the last backup failed" | Put right what the words after the colon say, then run `mcsctl backup`. |
| "the last backup saved the world, but …" | That backup is good, and the next one that ends well makes up for the rest. If it says this again the next day, the [jobs' log](../runbooks/README.md#when-something-fails) says why. |
| "the backup store is missing" | Look for the old store, such as a disk that isn't mounted. Don't make a new one in its place. See [the backup store](../runbooks/backup-store.md). |
| "the last terrain backup failed" | Put right what the words after the colon say. If the view is as you want it, [start the terrain backup by hand](../runbooks/setup-server.md#start-the-terrain-backup-by-hand), or wait for its next month. |
| "the last terrain backup saved the terrain, but …" | The terrain is saved, but the store wasn't cleaned up or checked. The [jobs' log](../runbooks/README.md#when-something-fails) says why. If the view is as you want it, [start it by hand](../runbooks/setup-server.md#start-the-terrain-backup-by-hand), or wait for its next month. |
| "the terrain store is damaged", at the end of either of these | Don't start the terrain backup. Follow [the terrain's store is damaged](../runbooks/backup-store.md#the-terrains-store-is-damaged) first. |
| "the terrain store is missing", "isn't the expected one" or "can't be read" | Look for the right store, such as on a disk that isn't mounted. Don't make a new one in its place. See [the terrain's store](../runbooks/backup-store.md#the-terrains-store). |
| "there is no terrain backup", or "the terrain backup is overdue" | If the view is as you want it, [start the terrain backup by hand](../runbooks/setup-server.md#start-the-terrain-backup-by-hand) and put right what it reports, or wait for its next month. |
| "the terrain's offsite copy is overdue" | On the Mac that makes the copies, run `mcsctl watch`. It makes a copy if one is due, or says why it can't. |
| "the offsite copy of the terrain failed: …" | Put right what it says, then run `mcsctl watch` on the Mac that makes the copies. It tries again if a copy is due. |

If a command fails, see [when something fails](../runbooks/README.md#when-something-fails).

## When to upgrade

The server never moves to a new Minecraft version by itself. Upgrade when `mcsctl status` shows no warnings, the mods and players' packs are ready, and you have time to play.

To see whether they are ready, run `mcsctl release <minecraft-version>` and answer `n`, which changes nothing. It refuses if a mod has no stable version yet, and warns of each pack on your Mac that isn't ready. It can't see your friends' Macs, so [send them the new files](../runbooks/client-packs.md) first.

Releasing the version you already run updates the mods and Fabric.

**A new Minecraft version converts the world, and `mcsctl` won't put an older version on it.** The way back is an undo, which loses everything played since the upgrade. So look round the world before everybody plays on. Follow [Make a release](../runbooks/release.md).

## When an upgrade goes badly

```mermaid
flowchart TD
  A{How did it end?}
  A -- "it didn't go ahead, and the game isn't held" --> B["You still have the old release.<br>Fix the reason, then try again"]
  A -- "the game stays held" --> C["Run the same command again.<br>Look first if told"]
  A -- "it went ahead, but something is wrong" --> D{"Can you lose what was<br>played since the upgrade?"}
  D -- "yes" --> E["Undo"]
  D -- "no" --> F["Wait for a mod's fix or take the mod out,<br>then release again"]
```

- **Fix the reason:** the message gives it. If it says your mod edit was taken back, make it again.
- **Held:** read [a stuck hold](../runbooks/stuck-hold.md) before lifting it by hand. After a failed undo or world trouble, that could cost the world.
- **Undo:** [undo a release](../runbooks/undo.md) brings back the old release and its world. Decide early. The replaced world stays on the disk until you [delete it](../runbooks/undo.md#delete-the-world-it-replaced).
- **Release again:** see [make a release](../runbooks/release.md), or [a game that keeps crashing](../runbooks/crashing-game.md).

If only the world is damaged, [restore a backup](../runbooks/restore.md), which keeps the release.
