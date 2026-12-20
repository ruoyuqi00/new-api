import argparse
import json
import tempfile
import time
import urllib.request
from pathlib import Path

SOURCE_URL = "https://ai.cangyuansuanli.cn/api/pricing/video-history"
MAX_RESPONSE_BYTES = 2 * 1024 * 1024
MAX_TASKS = 20
MAX_AGE_SECONDS = 900


def summarize(payload, model_mapping, now):
    data = payload.get("data") or {}
    generated_at = data.get("generated_at")
    if (
        payload.get("success") is not True
        or data.get("ready") is not True
        or type(generated_at) is not int
        or not -60 <= now - generated_at <= MAX_AGE_SECONDS
        or not isinstance(data.get("models"), dict)
    ):
        raise ValueError("Video history feed is missing or stale")

    models = {}
    for public_name, source_name in model_mapping.items():
        row = data["models"].get(source_name)
        if not isinstance(row, dict) or not isinstance(row.get("tasks"), list):
            continue

        results = [
            task["status"].lower()
            for task in row["tasks"]
            if isinstance(task, dict) and task.get("status") in ("SUCCESS", "FAILURE")
        ][-MAX_TASKS:]
        if not results:
            continue

        average_ms = row.get("average_ms")
        average_seconds = (
            round(average_ms / 1000)
            if type(average_ms) in (int, float)
            and 0 < average_ms <= 86_400_000
            and "success" in results
            else None
        )
        models[public_name] = {"results": results, "averageSeconds": average_seconds}

    return {"generatedAt": generated_at, "models": models}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("mapping", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--input", type=Path)
    args = parser.parse_args()

    model_mapping = json.loads(args.mapping.read_text(encoding="utf-8"))
    if args.input:
        raw = args.input.read_bytes()
    else:
        request = urllib.request.Request(SOURCE_URL, headers={"Accept": "application/json"})
        with urllib.request.urlopen(request, timeout=12) as response:
            raw = response.read(MAX_RESPONSE_BYTES + 1)
    if len(raw) > MAX_RESPONSE_BYTES:
        raise ValueError("Video history feed exceeds size limit")

    summary = summarize(json.loads(raw), model_mapping, time.time())
    if not summary["models"]:
        raise ValueError("Video history has no matching recent samples")

    with tempfile.NamedTemporaryFile(
        dir=args.output.parent, prefix=".video-history-", delete=False, mode="w",
        encoding="utf-8"
    ) as output:
        temp = Path(output.name)
        try:
            json.dump(summary, output, ensure_ascii=False, separators=(",", ":"))
            output.flush()
        except BaseException:
            output.close()
            temp.unlink(missing_ok=True)
            raise
    try:
        temp.chmod(0o644)
        temp.replace(args.output)
    finally:
        temp.unlink(missing_ok=True)


if __name__ == "__main__":
    main()

