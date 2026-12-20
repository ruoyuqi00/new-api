import argparse
import json
import tempfile
import time
import urllib.request
from pathlib import Path

SOURCE_URL = "https://ai.cangyuansuanli.cn/api/perf-metrics/listings"
MAX_RESPONSE_BYTES = 8 * 1024 * 1024
HOUR_SECONDS = 3600


def summarize(payload, model_names, now):
    listings = (payload.get("data") or {}).get("listings")
    if payload.get("success") is not True or not isinstance(listings, list):
        raise ValueError("Audio performance feed is unavailable")

    observed = set()
    seen = set()
    models = {}
    end = int(now) // HOUR_SECONDS * HOUR_SECONDS
    start = end - 23 * HOUR_SECONDS
    for listing in listings:
        if not isinstance(listing, dict):
            continue
        name, code = listing.get("model_name"), listing.get("code")
        windows = listing.get("recent_success_windows")
        if not isinstance(name, str) or name not in model_names or not isinstance(code, str) or not code or not isinstance(windows, list):
            continue
        if (name, code) in seen:
            continue
        seen.add((name, code))
        hours = {}
        for window in windows:
            if not isinstance(window, dict):
                continue
            stamp = window.get("start_ts")
            count = window.get("request_count")
            success = window.get("success_count")
            if (
                type(stamp) is not int or not start <= stamp <= end or stamp % HOUR_SECONDS
                or type(count) is not int or type(success) is not int
                or not 0 <= success <= count <= 10_000_000 or stamp in hours
            ):
                continue
            hours[stamp] = (count, success)
        if not hours or max(hours) < end - HOUR_SECONDS:
            continue
        observed.add(name)
        buckets = models.setdefault(name, [[0, 0] for _ in range(24)])
        for stamp, (count, success) in hours.items():
            bucket = buckets[(stamp - start) // HOUR_SECONDS]
            bucket[0] += count
            bucket[1] += success

    if not observed:
        raise ValueError("No current audio performance data in upstream feed")
    return {"generatedAt": int(now), "startsAt": start, "models": models}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("catalog", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--input", type=Path)
    args = parser.parse_args()

    models = set(json.loads(args.catalog.read_text(encoding="utf-8")))
    if args.input:
        raw = args.input.read_bytes()
    else:
        request = urllib.request.Request(SOURCE_URL, headers={"Accept": "application/json"})
        with urllib.request.urlopen(request, timeout=12) as response:
            raw = response.read(MAX_RESPONSE_BYTES + 1)
    if len(raw) > MAX_RESPONSE_BYTES:
        raise ValueError("Audio performance feed exceeds size limit")

    summary = summarize(json.loads(raw), models, time.time())
    temp = None
    try:
        with tempfile.NamedTemporaryFile(
            dir=args.output.parent, prefix=".audio-history-", delete=False, mode="w", encoding="utf-8"
        ) as output:
            temp = Path(output.name)
            json.dump(summary, output, separators=(",", ":"))
        temp.chmod(0o644)
        temp.replace(args.output)
    finally:
        if temp is not None:
            temp.unlink(missing_ok=True)


if __name__ == "__main__":
    main()
