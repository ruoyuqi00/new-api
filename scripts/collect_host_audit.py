#!/usr/bin/env python3
"""Publish a bounded, sanitized SSH and Fail2ban snapshot for the admin UI."""

import argparse
from collections import deque
from datetime import datetime, timedelta, timezone
import gzip
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile


SSH_AUTH = re.compile(
    r"^(Accepted|Failed) \S+ for (?:invalid user )?(\S+) from (\S+) port (\d+)(?:\s|$)"
)
SSH_CONNECTION = re.compile(r"^Connection from (\S+) port (\d+) on \S+ port (\d+)(?:\s|$)")
BAN = re.compile(r"\[([\w.-]+)\]\s+(Ban|Unban)\s+(\S+)(?:\s|$)")
LOG_TIME = re.compile(r"^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)(?:[,\.]\d+)?\s")
WINDOW_DAYS = 7
EVENTS_PER_SOURCE = 200
JOURNAL_LINES = 6000
FILE_TAIL_BYTES = 2 * 1024 * 1024
# The colon distinguishes a current firewall block from a Fail2ban jail name.
PERMANENT_FIREWALL_SOURCE = "firewall:permanent"


def journal_rows(filters):
    output = subprocess.run(
        ["journalctl", "--quiet", "--no-pager", "--output=json", "--output-fields=MESSAGE,_PID,_BOOT_ID",
         "--since", f"{WINDOW_DAYS} days ago", "--lines", str(JOURNAL_LINES), *filters],
        check=True, capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=15,
    ).stdout
    for line in output.splitlines():
        try:
            row = json.loads(line)
            timestamp = int(row["__REALTIME_TIMESTAMP"]) // 1_000_000
            message = row["MESSAGE"]
            if isinstance(message, str):
                yield timestamp, message, (row.get("_BOOT_ID"), row.get("_PID"))
        except (KeyError, TypeError, ValueError):
            continue


def normalized_ip(value):
    try:
        address = ipaddress.ip_address(value)
        return str(address) if "%" not in value else None
    except ValueError:
        return None


def ssh_events(rows):
    connections = {}
    for timestamp, message, process in rows:
        connection = SSH_CONNECTION.match(message)
        if connection and all(process):
            address, remote, local = connection.groups()
            connections[(process, address, remote)] = (timestamp, int(local))
            continue
        match = SSH_AUTH.match(message)
        if not match:
            continue
        status, username, address, remote = match.groups()
        ip = normalized_ip(address)
        if not ip:
            continue
        event = {
            "timestamp": timestamp,
            "kind": "ssh_success" if status == "Accepted" else "ssh_failure",
            "ip": ip,
            "username": username[:128],
            "remote_port": int(remote),
        }
        previous = connections.get((process, address, remote))
        if previous and 0 <= timestamp - previous[0] <= 600:
            event["local_port"] = previous[1]
        yield event


def fail2ban_events(rows, extra_jails):
    for timestamp, message, _ in rows:
        match = BAN.search(message)
        if match:
            jail, action, address = match.groups()
            if jail != "sshd" and not jail.startswith(("sshd-", "sshd_", "sshd.")) and jail not in extra_jails:
                continue
            ip = normalized_ip(address)
            if ip:
                yield {"timestamp": timestamp, "kind": action.lower(), "jail": jail, "ip": ip}


def fail2ban_file_rows(path):
    if not path.is_file():
        raise FileNotFoundError(path)
    rotated = Path(f"{path}.1")
    if not rotated.is_file():
        rotated = Path(f"{path}.1.gz")
    for source_path in (rotated, path):
        if not source_path.is_file():
            continue
        if source_path.suffix == ".gz":
            with gzip.open(source_path, "rt", encoding="utf-8", errors="replace") as source:
                rows = deque(source, maxlen=JOURNAL_LINES)
        else:
            with source_path.open("rb") as source:
                start = max(0, os.fstat(source.fileno()).st_size - FILE_TAIL_BYTES)
                source.seek(start)
                if start:
                    source.readline()
                data = source.read(FILE_TAIL_BYTES)
            rows = data.decode("utf-8", errors="replace").splitlines()[-JOURNAL_LINES:]
        for line in rows:
            match = LOG_TIME.match(line)
            if match:
                # Standard Fail2ban file timestamps use the host's local time.
                timestamp = datetime.fromisoformat(match[1]).timestamp()
                yield int(timestamp), line, None


def collect_events(read_events, cutoff):
    try:
        events = sorted((event for event in read_events() if event["timestamp"] >= cutoff),
                        key=lambda event: event["timestamp"], reverse=True)
        return "ok", events[:EVENTS_PER_SOURCE]
    except (OSError, subprocess.SubprocessError, ValueError):
        return "unavailable", []


def permanent_firewall_ips():
    addresses = set()
    try:
        ruleset = subprocess.run(
            ["/usr/sbin/nft", "-j", "list", "table", "inet", "yuapi_incident_ip_blocks"],
            check=True, capture_output=True, text=True, timeout=3,
        )
        for entry in json.loads(ruleset.stdout)["nftables"]:
            block_set = entry.get("set", {})
            if block_set.get("name") == "blocked_ipv4" and block_set.get("type") == "ipv4_addr":
                for value in block_set.get("elem", []):
                    if isinstance(value, str) and (address := normalized_ip(value)):
                        addresses.add(address)
    except (OSError, subprocess.SubprocessError, ValueError, KeyError):
        pass
    try:
        subprocess.run(
            ["/usr/sbin/iptables", "-w", "2", "-t", "raw", "-C", "PREROUTING",
             "-s", "77.239.124.66/32", "-m", "comment",
             "--comment", "yuapi-manual-ip-block-77-239-124-66", "-j", "DROP"],
            check=True, capture_output=True, timeout=3,
        )
        addresses.add("77.239.124.66")
    except (OSError, subprocess.SubprocessError):
        pass
    return sorted(addresses, key=ipaddress.IPv4Address)


def write_snapshot(output, snapshot):
    temporary_path = None
    try:
        with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=output.parent, delete=False) as spool:
            temporary_path = Path(spool.name)
            json.dump(snapshot, spool, separators=(",", ":"), ensure_ascii=False)
            spool.flush()
            os.fsync(spool.fileno())
        temporary_path.chmod(0o640)
        os.replace(temporary_path, output)
    finally:
        if temporary_path:
            temporary_path.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--fail2ban-log", type=Path, default=Path("/var/log/fail2ban.log"))
    parser.add_argument("--fail2ban-journal", action="store_true", help="read fail2ban.service from the system journal")
    parser.add_argument("--jail", action="append", default=[], help="include an additional SSH jail name")
    options = parser.parse_args()
    cutoff = int((datetime.now(timezone.utc) - timedelta(days=WINDOW_DAYS)).timestamp())
    ssh_status, ssh = collect_events(lambda: ssh_events(journal_rows([
        "_COMM=sshd", "_COMM=sshd-session", "_COMM=sshd-auth",
    ])), cutoff)

    def fail2ban_rows():
        if options.fail2ban_journal or not options.fail2ban_log.exists():
            yield from journal_rows(["_SYSTEMD_UNIT=fail2ban.service"])
        else:
            yield from fail2ban_file_rows(options.fail2ban_log)

    fail2ban_status, bans = collect_events(lambda: fail2ban_events(fail2ban_rows(), options.jail), cutoff)
    collected_at = int(datetime.now(timezone.utc).timestamp())
    available = 2 * EVENTS_PER_SOURCE - len(ssh) - len(bans)
    # Carry current blocks in the existing root-only snapshot. The UI presents
    # these rows separately; collected_at is not the time the block was added.
    current_blocks = [
        {"timestamp": collected_at, "kind": "ban", "jail": PERMANENT_FIREWALL_SOURCE, "ip": ip}
        for ip in permanent_firewall_ips()[:available]
    ]
    write_snapshot(options.output, {
        "collected_at": collected_at,
        "ssh": ssh_status,
        "fail2ban": fail2ban_status,
        "events": sorted(ssh + bans + current_blocks, key=lambda event: event["timestamp"], reverse=True),
    })


if __name__ == "__main__":
    main()
