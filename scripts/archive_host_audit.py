#!/usr/bin/env python3
"""Store individual SSH authentication results separately from system logs."""

import argparse
from collections import defaultdict
from datetime import datetime, timedelta, timezone
import fcntl
from hashlib import sha256
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

ZONE = timezone(timedelta(hours=8))
DAY = re.compile(r"\d{4}-\d\d-\d\d")
AUTH = re.compile(r"^(Accepted|Failed) (\S+) for (?:invalid user )?(\S+) from (\S+) port (\d+)\b")
CONNECTION = re.compile(r"^Connection from (\S+) port (\d+) on \S+ port (\d+)\b")
CONNECTION_TTL = 600


def atomic_lines(path, records):
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=path.parent, delete=False) as out:
            temporary = Path(out.name)
            for record in records:
                out.write(json.dumps(record, separators=(",", ":")) + "\n")
            out.flush()
            os.fsync(out.fileno())
            temporary.chmod(0o640)
        os.replace(temporary, path)
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)


def apply_cleanup(archive, requests):
    cutoff = ""
    today = datetime.now(ZONE).date().isoformat()
    for marker in requests.glob("*.request"):
        day = marker.stem
        if marker.is_symlink() or not marker.is_file() or not DAY.fullmatch(day) or day > today:
            continue
        try:
            datetime.strptime(day, "%Y-%m-%d")
        except ValueError:
            continue
        cutoff = max(cutoff, day)
    if cutoff:
        for path in archive.glob("*.jsonl"):
            if DAY.fullmatch(path.stem) and path.stem < cutoff:
                path.unlink(missing_ok=True)
    return cutoff


def update(archive, requests):
    cutoff = apply_cleanup(archive, requests)
    state = archive / ".checkpoint.json"
    saved = json.loads(state.read_text()) if state.is_file() else {}
    matches = r"^(Accepted|Failed) \S+ for .+ from \S+ port \d+|^Connection from \S+ port \d+ on \S+ port \d+"
    command = [
        "journalctl", "--quiet", "--no-pager", "-u", "ssh.service",
        "--output=json", "--output-fields=MESSAGE,_PID,_BOOT_ID", "--grep", matches,
    ]
    if saved.get("cursor"):
        command += ["--after-cursor", saved["cursor"]]
    elif cutoff:
        command += ["--since", "@" + str(int(datetime.fromisoformat(cutoff).replace(tzinfo=ZONE).timestamp()))]
    output = subprocess.run(command, capture_output=True, text=True, timeout=150, check=False)
    if output.returncode == 1 and not output.stdout and not output.stderr.strip():
        return
    output.check_returncode()
    cursor = saved.get("cursor", "")
    greatest = 0
    connections = saved.get("connections", {})
    groups = defaultdict(list)
    for line in output.stdout.splitlines():
        row = json.loads(line)
        cursor = row["__CURSOR"]
        micros = int(row["__REALTIME_TIMESTAMP"])
        stamp = micros // 1_000_000
        greatest = max(greatest, stamp)
        message = row.get("MESSAGE")
        if not isinstance(message, str):
            continue
        process = (row.get("_BOOT_ID"), row.get("_PID"))
        connection = CONNECTION.match(message)
        if connection:
            address, remote, local = connection.groups()
            if all(process):
                connections["|".join((*process, address, remote))] = (stamp, int(local))
            continue
        auth = AUTH.match(message)
        if not auth:
            continue
        status, authentication, user, address, remote = auth.groups()
        try:
            ip = ipaddress.ip_address(address)
        except ValueError:
            continue
        if "%" in address:
            continue
        day = datetime.fromtimestamp(stamp, ZONE).date().isoformat()
        if day < cutoff:
            continue
        event = {
            "id": sha256(cursor.encode()).hexdigest(),
            "micros": micros,
            "timestamp": stamp,
            "kind": "ssh_success" if status == "Accepted" else "ssh_failure",
            "authentication": authentication[:64],
            "username": user[:128],
            "ip": str(getattr(ip, "ipv4_mapped", None) or ip),
            "remote_port": int(remote),
        }
        if all(process):
            connected = connections.get("|".join((*process, address, remote)))
            if connected and 0 <= stamp - connected[0] <= CONNECTION_TTL:
                event["local_port"] = connected[1]
        groups[day].append(event)
    for day, events in groups.items():
        cutoff = max(cutoff, apply_cleanup(archive, requests))
        if day < cutoff:
            continue
        path = archive / (day + ".jsonl")
        if path.is_file():
            with path.open(encoding="utf-8") as existing:
                events.extend(json.loads(line) for line in existing)
        deduplicated = {event["id"]: event for event in events}
        atomic_lines(path, sorted(deduplicated.values(), key=lambda e: (e["micros"], e["id"]), reverse=True))
    if cursor:
        keep_since = max(greatest, int(datetime.now(ZONE).timestamp())) - CONNECTION_TTL
        atomic_lines(state, [{"cursor": cursor, "connections": {
            key: entry for key, entry in connections.items() if entry[0] >= keep_since
        }}])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archive", type=Path, required=True)
    parser.add_argument("--cleanup", type=Path, required=True)
    config = parser.parse_args()
    with (config.archive / ".archive.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        update(config.archive, config.cleanup)


if __name__ == "__main__":
    main()
