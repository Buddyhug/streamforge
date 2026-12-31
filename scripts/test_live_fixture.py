#!/usr/bin/env python3
"""Generate and check a loopback-only Xtream fixture with Python 3, ffmpeg and ffprobe.

Run without arguments for the smoke test. --serve starts the fixture and
prints its loopback base URL. The dummy login is demo / demo. Add
&omit=102 to /xmltv.php to simulate a missing channel, or &omit=all for an
empty refresh. /get.php serves the corresponding complete M3U. Never
pass real credentials. No StreamForge instance, Android device or subscription
is contacted. Finite silent clips test delivery and decoding, not live timing.
"""
import argparse
import json
import os
import subprocess
import tempfile
import threading
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import ProxyHandler, build_opener
from xml.etree import ElementTree


LIVE = "/live/demo/demo/"
SIGNED = "?sig=fixture%2Bdemo&v=1"
FRAMES = 30


def generate(directory):
    # Encode once. HLS segments are contiguous TS and use relative playlist URIs.
    command = [
        "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i",
        "testsrc2=size=160x90:rate=10", "-frames:v", str(FRAMES), "-an",
        "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast",
        "-g", "10", "-sc_threshold", "0", "-f", "hls", "-hls_time", "1",
        "-hls_playlist_type", "vod", "-hls_segment_filename", "part%d.ts",
        "index.m3u8",
    ]
    subprocess.run(command, cwd=directory, check=True, timeout=20)
    return {p.name: p.read_bytes() for p in Path(directory).iterdir()}


def routes(base, files):
    hls = ("application/vnd.apple.mpegurl", files["index.m3u8"])
    segments = {k: files[k] for k in sorted(files) if k.endswith(".ts")}
    ts = ("video/mp2t", b"".join(segments.values()))
    streams = [
        (101, "Dual format", "", "ts"),
        (102, "Fixed HLS", base + "/signed/102.m3u8" + SIGNED, "m3u8"),
        (103, "Broken feed", "", "ts"),
        (104, "Fixed TS", base + "/signed/104.ts" + SIGNED, "ts"),
    ]
    rows = [
        dict(stream_id=i, name=name, stream_type="live", category_id="1",
             epg_channel_id=f"demo.{i}", direct_source=url, container_extension=ext)
        for i, name, url, ext in streams
    ]
    media = {
        LIVE + "101.ts": ts,
        LIVE + "101.m3u8": hls,
        "/signed/102.m3u8" + SIGNED: hls,
        "/signed/104.ts" + SIGNED: ts,
    }
    for root in (LIVE, "/signed/"):
        for name, data in segments.items():
            media[root + name] = ("video/mp2t", data)
    m3u = "#EXTM3U\n" + "".join(
        f'#EXTINF:-1 tvg-id="demo.{i}" group-title="Fixture",{name}\n'
        f'{url or base + LIVE + str(i) + "." + ext}\n'
        for i, name, url, ext in streams
    )
    api = {
        "": {"user_info": {"auth": 1, "username": "demo", "status": "Active",
                           "allowed_output_formats": ["ts", "m3u8"]},
             "server_info": {"timezone": "UTC"}},
        "get_live_categories": [{"category_id": "1", "category_name": "Fixture"}],
        "get_live_streams": rows,
    }

    def guide(omit):
        now = datetime.now(timezone.utc)
        start, stop = [(now + timedelta(hours=h)).strftime("%Y%m%d%H%M%S +0000")
                       for h in (-1, 1)]
        tv = ElementTree.Element("tv")
        keep = [(i, name) for i, name, _, _ in streams if omit not in ("all", str(i))]
        for i, name in keep:
            channel = ElementTree.SubElement(tv, "channel", id=f"demo.{i}")
            ElementTree.SubElement(channel, "display-name").text = name
        for i, name in keep:
            row = ElementTree.SubElement(tv, "programme", channel=f"demo.{i}",
                                         start=start, stop=stop)
            ElementTree.SubElement(row, "title").text = name + " test"
        return ElementTree.tostring(tv)

    class Provider(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass  # Request paths can include credentials.

        def do_GET(self):
            u = urlsplit(self.path)
            if u.path in ("/player_api.php", "/get.php", "/xmltv.php"):
                q = parse_qs(u.query)
                if q.get("username") != ["demo"] or q.get("password") != ["demo"]:
                    return self.send_error(401)
                if u.path == "/xmltv.php":
                    mime, data = "application/xml", guide(q.get("omit", [""])[0])
                elif u.path == "/get.php":
                    mime, data = "audio/x-mpegurl", m3u.encode()
                else:
                    action = q.get("action", [""])[0]
                    if action not in api:
                        return self.send_error(404)
                    mime, data = "application/json", json.dumps(api[action]).encode()
            elif self.path in media:
                mime, data = media[self.path]
            else:
                return self.send_error(404)
            self.send_response(200)
            self.send_header("Content-Type", mime)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

    return Provider


def check(base):
    opener = build_opener(ProxyHandler({}))
    auth = "?username=demo&password=demo"
    api = base + "/player_api.php" + auth
    with opener.open(base + "/get.php" + auth, timeout=5) as response:
        if response.read().count(b"#EXTINF:") != 4:
            raise SystemExit("Expected four M3U entries")
    for omit, count in (("", 4), ("102", 3), ("all", 0)):
        with opener.open(base + "/xmltv.php" + auth + "&omit=" + omit, timeout=5) as response:
            root = ElementTree.parse(response)
            if len(root.findall("channel")) != count or len(root.findall("programme")) != count:
                raise SystemExit("Unexpected XMLTV fixture size")
    print("PASS: M3U plus full, missing-channel and empty XMLTV fixtures")
    with opener.open(api + "&action=get_live_streams", timeout=5) as response:
        rows = json.load(response)
    direct = {row["stream_id"]: row["direct_source"] for row in rows}
    if direct[101] or direct[103]:
        raise SystemExit("Expected two channels without a direct source")
    ts = base + LIVE + "101.ts"
    for label, url, parser in (
        ("101 TS", ts, "mpegts"),
        ("101 HLS", base + LIVE + "101.m3u8", "hls"),
        ("102 fixed HLS", direct[102], "hls"),
        ("104 fixed TS", direct[104], "mpegts"),
        ("Mismatch", ts, "hls"),
    ):
        cmd = ["ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0",
               "-show_entries", "stream=nb_read_frames", "-of", "json", "-f", parser]
        # Keep even loopback traffic off any configured environment proxy.
        result = subprocess.run(cmd + [url], capture_output=True, timeout=10,
                                env={**os.environ, "no_proxy": "127.0.0.1"})
        if label == "Mismatch":
            if result.returncode == 0:
                raise SystemExit("Expected the forced HLS parser to reject TS")
            print("PASS: TS rejected by the forced HLS parser")
        elif result.returncode or json.loads(result.stdout).get("streams") != [
            {"nb_read_frames": str(FRAMES)}
        ]:
            raise SystemExit(f"Decode failed for {label}")
        else:
            print(f"PASS: {label} decoded {FRAMES} frames")
    for endpoint in (LIVE + "103.ts", LIVE + "103.m3u8", "/signed/102.m3u8"):
        try:
            with opener.open(base + endpoint, timeout=5):
                raise SystemExit("Expected a missing or unsigned feed to fail")
        except HTTPError as error:
            if error.code != 404:
                raise SystemExit(f"Expected 404, got {error.code}") from None
    print("PASS: broken feeds and unsigned request returned 404")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--serve", action="store_true", help="serve locally instead of running the smoke test")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as directory:
        files = generate(directory)
    with ThreadingHTTPServer(("127.0.0.1", 0), BaseHTTPRequestHandler) as server:
        base = f"http://127.0.0.1:{server.server_port}"
        server.RequestHandlerClass = routes(base, files)
        if args.serve:
            print(base, flush=True)
            try:
                server.serve_forever()
            except KeyboardInterrupt:
                pass
            return
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            check(base)
        finally:
            server.shutdown()


if __name__ == "__main__":
    main()
