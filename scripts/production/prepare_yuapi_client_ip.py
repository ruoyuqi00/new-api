"""Prepare, without applying, the YuAPI-only Caddy client-IP correction."""
import copy
import argparse
import ipaddress
import json
import re
from pathlib import Path

# Official https://api.cloudflare.com/client/v4/ips snapshot, 2026-10-09.
CLOUDFLARE_RANGES = "173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22 2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32".split()
YUAPI_HOSTS = {"yuaiapi.com", "www.yuaiapi.com", "api.yuaiapi.com", "global.yuaiapi.com", "vip.yuaiapi.com"}


def client_ip_pattern():
    octet = r"(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])"
    ipv4 = octet + r"(?:\." + octet + r"){3}"
    hextet = r"[0-9a-fA-F]{1,4}"
    patterns = [ipv4, "(?:" + hextet + ":){7}" + hextet, "(?:" + hextet + ":){6}" + ipv4]
    # IPv6 compression must omit at least one of its eight 16-bit groups.
    for left_count in range(8):
        left = "" if left_count == 0 else hextet + "(?::" + hextet + "){" + str(left_count - 1) + "}"
        right_max = 7 - left_count
        right = "" if right_max == 0 else "(?:" + hextet + "(?::" + hextet + "){0," + str(right_max - 1) + "})?"
        patterns.append(left + "::" + right)
        if left_count <= 5:
            right_max = 5 - left_count
            right = "" if right_max == 0 else "(?:" + hextet + "(?::" + hextet + "){0," + str(right_max - 1) + "}:)?"
            patterns.append(left + "::" + right + ipv4)
    return "^(?:" + "|".join(patterns) + ")$"


def client_ip_routes(proxy):
    proxy = copy.deepcopy(proxy)
    headers = proxy.setdefault("headers", {}).setdefault("request", {}).setdefault("set", {})
    for name in ("X-Forwarded-For", "X-Real-Ip"):
        headers[name] = ["{http.vars.yuapi_client_ip}"]
    return [
        {"handle": [{"handler": "vars", "yuapi_client_ip": "{http.request.remote.host}"}]},
        {"match": [{"remote_ip": {"ranges": CLOUDFLARE_RANGES}, "header_regexp": {"Cf-Connecting-Ip": {"pattern": client_ip_pattern()}}}], "handle": [{"handler": "vars", "yuapi_client_ip": "{http.request.header.Cf-Connecting-Ip}"}]},
        {"handle": [proxy]},
    ]


def prepare_config(config, upstream):
    if not re.fullmatch(r"[a-zA-Z0-9_.-]+:3000", upstream):
        raise ValueError("expected one YuAPI container on port 3000")
    result = copy.deepcopy(config)
    targets = []

    def visit(node, hosts=()):
        if isinstance(node, list):
            for item in node:
                visit(item, hosts)
            return
        if not isinstance(node, dict):
            return
        matches = node.get("match", [])
        host_matches = [match.get("host") for match in matches if isinstance(match, dict)] if isinstance(matches, list) else []
        if any(host_matches):
            if not all(host_matches):
                raise ValueError("mixed scoped and unscoped host match")
            hosts = tuple(host for match in host_matches for host in match)
        if node.get("@id", "").startswith("yuapi-real-client-ip-"):
            proxy = node.get("routes", [{}])[-1].get("handle", [{}])[0]
            if proxy.get("upstreams") != [{"dial": upstream}] or not hosts or not set(hosts) <= YUAPI_HOSTS:
                raise ValueError("unexpected existing client-IP wrapper")
            if node.get("routes") != client_ip_routes(proxy):
                raise ValueError("existing wrapper does not match the reviewed policy")
            targets.append(hosts)
            return
        if node.get("handler") == "reverse_proxy" and any(item.get("dial") == upstream for item in node.get("upstreams", [])):
            if node.get("upstreams") != [{"dial": upstream}] or not hosts or not set(hosts) <= YUAPI_HOSTS:
                raise ValueError("target proxy is not exclusive to YuAPI")
            targets.append(hosts)
            wrapper = {"@id": "yuapi-real-client-ip-" + str(len(targets)), "handler": "subroute", "routes": client_ip_routes(node)}
            node.clear()
            node.update(wrapper)
            return
        for value in node.values():
            if isinstance(value, (dict, list)):
                visit(value, hosts)

    visit(result)
    if len(targets) != 2 or set(host for hosts in targets for host in hosts) != YUAPI_HOSTS:
        raise ValueError("expected exactly the two current YuAPI proxy routes")
    return result


def prepare_caddyfile(text, upstream):
    depth = 0
    hosts = set()
    targets = []
    for raw in text.splitlines():
        line = raw.strip()
        if line.startswith("#"):
            continue
        if depth == 0 and line.endswith("{"):
            hosts = set(line[:-1].replace(",", " ").split())
        if line.startswith("reverse_proxy " + upstream + " "):
            if not hosts or not hosts <= YUAPI_HOSTS:
                raise ValueError("Caddyfile target is not exclusive to YuAPI")
            targets.append(hosts.copy())
        if line.endswith("{"):
            depth += 1
        elif line == "}":
            depth -= 1
        if depth < 0:
            raise ValueError("unexpected Caddyfile block structure")
    if depth != 0 or len(targets) != 2 or set().union(*targets) != YUAPI_HOSTS:
        raise ValueError("Caddyfile must contain exactly the two current YuAPI routes")
    pattern = re.compile(r"(?m)^(?P<indent>[ \t]*)reverse_proxy " + re.escape(upstream) + r" \{\n(?P<body>.*?)^(?P=indent)\}", re.DOTALL)
    matches = list(pattern.finditer(text))
    if len(matches) != 2:
        raise ValueError("expected two unmodified YuAPI Caddyfile proxies")
    replacements = []
    for match in matches:
        indent = match["indent"]
        body = match["body"]
        for name in ("X-Real-IP", "X-Forwarded-For"):
            old = f"header_up {name} {{remote_host}}"
            if body.count(old) != 1:
                raise ValueError("unexpected forwarded-header configuration")
            body = body.replace(old, f"header_up {name} {{http.vars.yuapi_client_ip}}")
        original = indent + "reverse_proxy " + upstream + " {\n" + body + indent + "}"
        original = "\n".join("\t" + line for line in original.splitlines())
        prefix = (indent + "route {\n" + indent + "\tvars yuapi_client_ip {remote_host}\n"
            + indent + "\t@yuapi_cloudflare {\n" + indent + "\t\tremote_ip " + " ".join(CLOUDFLARE_RANGES) + "\n"
            + indent + "\t\theader_regexp CF-Connecting-IP " + client_ip_pattern() + "\n" + indent + "\t}\n"
            + indent + "\tvars @yuapi_cloudflare yuapi_client_ip {http.request.header.Cf-Connecting-Ip}\n")
        replacements.append((match.start(), match.end(), prefix + original + "\n" + indent + "}"))
    for start, end, replacement in reversed(replacements):
        text = text[:start] + replacement + text[end:]
    return text


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--upstream", required=True)
    parser.add_argument("--caddyfile", type=Path)
    parser.add_argument("--caddyfile-output", type=Path)
    args = parser.parse_args()
    if bool(args.caddyfile) != bool(args.caddyfile_output):
        parser.error("both Caddyfile paths must be supplied together")
    inputs = [args.input] + ([args.caddyfile] if args.caddyfile else [])
    outputs = [args.output] + ([args.caddyfile_output] if args.caddyfile_output else [])
    if len({path.resolve() for path in inputs + outputs}) != len(inputs + outputs) or any(path.exists() for path in outputs):
        parser.error("outputs must be new paths, separate from the input snapshots")
    for network in CLOUDFLARE_RANGES:
        ipaddress.ip_network(network)
    config = prepare_config(json.loads(args.input.read_text(encoding="utf-8-sig")), args.upstream)
    caddyfile = prepare_caddyfile(args.caddyfile.read_text(encoding="utf-8-sig"), args.upstream) if args.caddyfile else None
    args.output.write_text(json.dumps(config, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    if caddyfile is not None:
        args.caddyfile_output.write_text(caddyfile, encoding="utf-8")
    print("Prepared two YuAPI proxy routes; no configuration was applied.")


if __name__ == "__main__":
    main()
