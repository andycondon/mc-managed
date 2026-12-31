"""Checks what is staged in the infra repo, and names each thing to fix.

- Every compose file parses.
- A secrets file is encrypted.
- The Minecraft version changes only in the commit after a hold, which is the
  game at 0 replicas. ALLOW_VERSION_CHANGE=1 lets it through.
- The game never starts without a Minecraft version, as when the first release is
  refused: its image would run the newest, and convert the world to it.
- The game has the time to stop cleanly, and a job never makes an empty store.
"""

import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

GAME = "minecraft"
STORE = "/backups"
STORE_JOBS = ("backup", "protect", "undo", "backup-terrain")


def run(*command):
    return subprocess.run(command, capture_output=True, text=True)


def compose(file):
    """What Docker reads in a compose file, or None and what it said."""
    got = run("docker", "compose", "--file", str(file), "config", "--format", "json")
    if got.returncode != 0:
        return None, got.stderr.strip()
    return json.loads(got.stdout), ""


def seconds(length):
    """A length of time such as 20m, 1h30m or 20m0s, in seconds."""
    parts = re.findall(r"(\d+)(h|m|s)", str(length))
    if not parts or "".join(n + unit for n, unit in parts) != str(length):
        return None
    return sum(int(n) * {"h": 3600, "m": 60, "s": 1}[unit] for n, unit in parts)


def version(project):
    game = project["services"].get(GAME, {})
    return (game.get("environment") or {}).get("VERSION") or ""


def held(project):
    game = project["services"].get(GAME, {})
    return (game.get("deploy") or {}).get("replicas") == 0


def stop_faults(name, folder, project):
    """What could cut the game's stop short."""
    game = project["services"][GAME]
    environment = game.get("environment") or {}
    grace = seconds(game.get("stop_grace_period", "10s"))
    try:
        needs = int(environment["STOP_SERVER_ANNOUNCE_DELAY"]) + int(environment["STOP_DURATION"])
    except (KeyError, TypeError, ValueError):
        yield f"{name}: the game needs STOP_SERVER_ANNOUNCE_DELAY and STOP_DURATION, each in seconds"
    else:
        if grace is None or grace <= needs:
            yield f"{name}: the game's stop_grace_period has to be longer than STOP_SERVER_ANNOUNCE_DELAY plus STOP_DURATION, {needs}s"

    settings = folder / ".doco-cd.yaml"
    text = settings.read_text() if settings.exists() else ""
    found = re.search(r"^\s+restart_timeout:\s*[\"']?(\w+)", text, re.MULTILINE)
    restart = seconds(found[1]) if found else None
    if restart is None or grace is None or restart <= grace:
        yield f"{name}: restart_timeout in the .doco-cd.yaml beside it has to be longer than the game's stop_grace_period"


def store_faults(name, project):
    """What could make a job back up to a store that isn't there."""
    for job in STORE_JOBS:
        for volume in project["services"].get(job, {}).get("volumes") or []:
            # Docker leaves create_host_path out when it isn't set, which means true.
            if volume.get("target") == STORE and (volume.get("bind") or {}).get("create_host_path") is not False:
                yield f"{name}: {job} has to mount {STORE} with create_host_path: false"


def version_faults(name, project, scratch):
    """A start on no chosen version, or a version changed by hand, which would skip
    the protected backup."""
    if not version(project) and not held(project):
        yield f"{name}: the game has no Minecraft version yet, so it has to stay at 0 replicas: `mcsctl release` starts it"
    if os.environ.get("ALLOW_VERSION_CHANGE") == "1":
        return
    last = run("git", "show", f"HEAD:{name}")
    if last.returncode != 0:
        return  # a new file, or the first commit
    file = scratch / "last.yaml"
    file.write_text(last.stdout)
    before, _ = compose(file)
    if before and version(before) != version(project) and not held(before):
        yield f"{name}: the Minecraft version changes with no hold in the commit before: use `mcsctl release`"


def faults(staged, scratch):
    for file in sorted(staged.rglob("*.env")):
        text = file.read_text()
        if "ENC[" not in text or "sops_" not in text:
            yield f"{file.relative_to(staged)}: not encrypted: edit it with sops"
    for file in sorted(staged.rglob("*compose.yaml")):
        name = str(file.relative_to(staged))
        project, said = compose(file)
        if project is None:
            yield f"{name}: {said}"
        elif GAME in project["services"]:
            yield from stop_faults(name, file.parent, project)
            yield from store_faults(name, project)
            yield from version_faults(name, project, scratch)


def main():
    top = run("git", "rev-parse", "--show-toplevel").stdout.strip()
    os.chdir(top)
    with tempfile.TemporaryDirectory() as folder:
        scratch = pathlib.Path(folder)
        staged = scratch / "staged"
        staged.mkdir()
        subprocess.run(["git", "checkout-index", "--all", f"--prefix={staged}/"], check=True)
        found = list(faults(staged, scratch))
    for fault in found:
        print(fault, file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main())
