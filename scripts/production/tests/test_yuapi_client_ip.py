import copy
import importlib.util
import unittest
import os
import json
import socket
import subprocess
import tempfile
import http.client
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

MODULE_PATH = Path(__file__).resolve().parents[1] / "prepare_yuapi_client_ip.py"


def fixture():
    proxy = {"handler": "reverse_proxy", "upstreams": [{"dial": "yuapi-current:3000"}], "headers": {"request": {"set": {"X-Forwarded-For": ["{http.request.remote.host}"], "X-Real-Ip": ["{http.request.remote.host}"], "X-Forwarded-Proto": ["{http.request.scheme}"]}}}}
    return {"admin": {"listen": "127.0.0.1:2019"}, "apps": {"http": {"servers": {"srv0": {"listen": [":443"], "routes": [
        {"match": [{"host": ["yuaiapi.com", "www.yuaiapi.com", "api.yuaiapi.com", "global.yuaiapi.com"]}], "handle": [copy.deepcopy(proxy)]},
        {"match": [{"host": ["vip.yuaiapi.com"]}], "handle": [copy.deepcopy(proxy)]},
        {"match": [{"host": ["sub2.yuaiapi.com"]}], "handle": [{"handler": "reverse_proxy", "upstreams": [{"dial": "sub2:8080"}]}]},
    ]}}}}}


class ClientIPPreparationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        spec = importlib.util.spec_from_file_location("prepare_yuapi_client_ip", MODULE_PATH)
        cls.module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.module)

    def test_preparation_is_scoped_idempotent_and_preserves_other_projects(self):
        original = fixture()
        before = copy.deepcopy(original)
        result = self.module.prepare_config(original, "yuapi-current:3000")
        self.assertEqual(original, before, "the input snapshot must not be mutated")
        server = result["apps"]["http"]["servers"]["srv0"]
        self.assertNotIn("trusted_proxies", server, "shared server trust settings must remain unchanged")
        self.assertEqual(server["routes"][2], before["apps"]["http"]["servers"]["srv0"]["routes"][2])
        self.assertEqual(self.module.prepare_config(result, "yuapi-current:3000"), result)
        self.assertEqual(result["admin"], before["admin"])
        for route in server["routes"][:2]:
            wrapper = route["handle"][0]
            self.assertEqual(wrapper["handler"], "subroute")
            proxy = wrapper["routes"][-1]["handle"][0]
            self.assertEqual(proxy["upstreams"], [{"dial": "yuapi-current:3000"}])
            self.assertEqual(proxy["headers"]["request"]["set"]["X-Forwarded-Proto"], ["{http.request.scheme}"])
            self.assertEqual(proxy["headers"]["request"]["set"]["X-Forwarded-For"], ["{http.vars.yuapi_client_ip}"])

    def test_refuses_missing_duplicate_or_mixed_project_targets(self):
        original = fixture()
        with self.assertRaises(ValueError):
            self.module.prepare_config(original, "other:3000")
        for change in ["missing", "duplicate", "mixed-host"]:
            with self.subTest(change=change):
                snapshot = fixture()
                routes = snapshot["apps"]["http"]["servers"]["srv0"]["routes"]
                if change == "missing":
                    del routes[1]
                elif change == "duplicate":
                    routes.append(copy.deepcopy(routes[1]))
                else:
                    routes[0]["match"][0]["host"].append("sub2.yuaiapi.com")
                with self.assertRaises(ValueError):
                    self.module.prepare_config(snapshot, "yuapi-current:3000")

    def test_caddyfile_rejects_wrong_site_scope_and_preserves_untargeted_text(self):
        proxy = "\treverse_proxy yuapi-current:3000 {\n\t\theader_up X-Real-IP {remote_host}\n\t\theader_up X-Forwarded-For {remote_host}\n\t}\n"
        other = "sub2.yuaiapi.com {\n\treverse_proxy sub2:8080\n}\n"
        text = "yuaiapi.com, www.yuaiapi.com, api.yuaiapi.com, global.yuaiapi.com {\n" + proxy + "}\nvip.yuaiapi.com {\n" + proxy + "}\n" + other
        prepared = self.module.prepare_caddyfile(text, "yuapi-current:3000")
        self.assertTrue(prepared.endswith(other))
        self.assertEqual(prepared.count("vars yuapi_client_ip {remote_host}"), 2)
        for replacement in ["sub2.yuaiapi.com", "yuaiapi.com, sub2.yuaiapi.com"]:
            with self.subTest(host=replacement):
                wrong = text.replace("yuaiapi.com, www.yuaiapi.com, api.yuaiapi.com, global.yuaiapi.com", replacement)
                with self.assertRaises(ValueError):
                    self.module.prepare_caddyfile(wrong, "yuapi-current:3000")

    @unittest.skipUnless(os.environ.get("CADDY_BINARY"), "set CADDY_BINARY to run the actual reverse-proxy regression")
    def test_real_caddy_accepts_only_cloudflare_peer_identity_and_separates_visitors(self):
        class EchoHeaders(BaseHTTPRequestHandler):
            def do_GET(self):
                self.send_response(200)
                self.end_headers()
                self.wfile.write(json.dumps(dict(self.headers.items())).encode())

            def log_message(self, *args):
                pass

        upstream = ThreadingHTTPServer(("127.0.0.1", 0), EchoHeaders)
        worker = threading.Thread(target=upstream.serve_forever, daemon=True)
        worker.start()
        with socket.socket() as reservation:
            reservation.bind(("127.0.0.1", 0))
            port = reservation.getsockname()[1]
        config = self.module.prepare_config(fixture(), "yuapi-current:3000")
        config["admin"] = {"disabled": True}
        server = config["apps"]["http"]["servers"]["srv0"]
        server["listen"] = [f"127.0.0.1:{port}"]
        server["automatic_https"] = {"disable": True}
        for route in server["routes"][:2]:
            nested = route["handle"][0]["routes"]
            # The fixture represents a CF TCP peer using a second loopback IP.
            nested[1]["match"][0]["remote_ip"]["ranges"] = ["127.0.0.2/32"]
            nested[-1]["handle"][0]["upstreams"] = [{"dial": f"127.0.0.1:{upstream.server_port}"}]
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "test.json"
            path.write_text(json.dumps(config), encoding="utf-8")
            with (Path(directory) / "caddy.log").open("wb") as logfile:
                process = subprocess.Popen([os.environ["CADDY_BINARY"], "run", "--config", str(path)], stdout=logfile, stderr=logfile)
                try:
                    deadline = time.monotonic() + 10
                    while True:
                        try:
                            with socket.create_connection(("127.0.0.1", port), timeout=0.2):
                                break
                        except OSError:
                            if process.poll() is not None or time.monotonic() > deadline:
                                self.fail("local Caddy did not start: " + (Path(directory) / "caddy.log").read_text())
                            time.sleep(0.05)
                    cases = [
                        ("127.0.0.2", "198.51.100.17", "198.51.100.17"),
                        ("127.0.0.2", "198.51.100.18", "198.51.100.18"),
                        ("127.0.0.2", "2001:db8::17", "2001:db8::17"),
                        ("127.0.0.2", "::ffff:198.51.100.17", "::ffff:198.51.100.17"),
                        ("127.0.0.2", "999.1.2.3", "127.0.0.2"),
                        ("127.0.0.2", ":", "127.0.0.2"),
                        ("127.0.0.2", "198.51.100.17, 198.51.100.18", "127.0.0.2"),
                        ("127.0.0.2", "", "127.0.0.2"),
                        ("127.0.0.3", "198.51.100.17", "127.0.0.3"),
                    ]
                    for peer, visitor, expected in cases:
                        with self.subTest(peer=peer, visitor=visitor):
                            connection = http.client.HTTPConnection("127.0.0.1", port, source_address=(peer, 0), timeout=3)
                            connection.request("GET", "/", headers={"Host": "yuaiapi.com", "CF-Connecting-IP": visitor, "X-Forwarded-For": "192.0.2.99", "X-Real-IP": "192.0.2.98"})
                            response = connection.getresponse()
                            self.assertEqual(response.status, 200)
                            headers = {key.lower(): value for key, value in json.loads(response.read()).items()}
                            self.assertEqual(headers["x-forwarded-for"], expected)
                            self.assertEqual(headers["x-real-ip"], expected)
                            connection.close()
                finally:
                    process.terminate()
                    process.wait(timeout=10)
                    upstream.shutdown()
                    upstream.server_close()
                    worker.join(timeout=5)


if __name__ == "__main__":
    unittest.main()
