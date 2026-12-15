#!/usr/bin/env python3
"""
Seed StreamForge with realistic demo M3U, XMLTV, PPV/AED profile, and a curated layout.

Usage:
  python3 scripts/seed_demo.py
  STREAMFORGE_URL=http://localhost:3000 ADMIN_PASSWORD=changeme_admin_password python3 scripts/seed_demo.py
"""

import datetime
import json
import os
import sys
import urllib.request
import urllib.error

BASE_URL = os.environ.get("STREAMFORGE_URL", "http://localhost:3000").rstrip("/")
USERNAME = os.environ.get("ADMIN_USERNAME", "admin")
PASSWORD = os.environ.get("ADMIN_PASSWORD", "changeme_admin_password")


def api_json(method, path, body=None, token=None):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    data = json.dumps(body).encode("utf-8") if body is not None else None
    req = urllib.request.Request(BASE_URL + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))


def api_upload(path, field_name, filename, content_bytes, extra_fields, token):
    boundary = "----StreamForgeSeedBoundary98765"
    parts = []
    for k, v in extra_fields.items():
        parts.append(
            f"--{boundary}\r\n"
            f'Content-Disposition: form-data; name="{k}"\r\n\r\n'
            f"{v}\r\n".encode("utf-8")
        )
    parts.append(
        f"--{boundary}\r\n"
        f'Content-Disposition: form-data; name="{field_name}"; filename="{filename}"\r\n'
        f"Content-Type: application/octet-stream\r\n\r\n".encode("utf-8")
        + content_bytes
        + b"\r\n"
    )
    parts.append(f"--{boundary}--\r\n".encode("utf-8"))
    payload = b"".join(parts)

    req = urllib.request.Request(
        BASE_URL + path,
        data=payload,
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": f"multipart/form-data; boundary={boundary}",
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=60) as resp:
        return json.loads(resp.read().decode("utf-8"))


def main():
    print(f"Signing in to {BASE_URL} as {USERNAME}...")
    login = api_json("POST", "/api/v1/auth/login", {"username": USERNAME, "password": PASSWORD})
    token = login["token"]
    admin_id = login["user"]["id"]

    # 1. Upload sample M3U playlist
    sample_m3u = """#EXTM3U
#EXTINF:-1 tvg-id="espn.us" tvg-logo="https://upload.wikimedia.org/wikipedia/commons/2/2f/ESPN_wordmark.svg" group-title="US Sports" catchup="default" catchup-days="7",US | ESPN FHD
https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8
#EXTINF:-1 tvg-id="fs1.us" group-title="US Sports",US | Fox Sports 1 4K
https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8
#EXTINF:-1 tvg-id="cnn.us" group-title="US News",US | CNN HD
https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8
#EXTINF:-1 tvg-id="hbo.east.us" group-title="Movies & HBO",US | HBO East FHD
https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8
#EXTINF:-1 group-title="PPV Events",PPV 01 | UFC 320: Fighter A vs Fighter B (Sat 10:00 PM ET)
https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8
""".encode("utf-8")
    src = api_upload("/api/v1/sources/upload", "file", "demo-provider.m3u8", sample_m3u, {"name": "Demo IPTV Provider"}, token)
    source_id = src["id"]
    print(f"Uploaded Demo M3U source ({source_id}): {src['stats']}")

    # 2. Upload sample XMLTV guide
    now = datetime.datetime.now(datetime.timezone.utc).replace(minute=0, second=0, microsecond=0)
    t0 = now.strftime("%Y%m%d%H%M%S +0000")
    t1 = (now + datetime.timedelta(hours=2)).strftime("%Y%m%d%H%M%S +0000")
    t2 = (now + datetime.timedelta(hours=4)).strftime("%Y%m%d%H%M%S +0000")
    sample_xml = f"""<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="espn.us"><display-name>ESPN</display-name></channel>
  <channel id="fs1.us"><display-name>Fox Sports 1</display-name></channel>
  <channel id="cnn.us"><display-name>CNN</display-name></channel>
  <channel id="hbo.east.us"><display-name>HBO East</display-name></channel>
  <programme start="{t0}" stop="{t1}" channel="espn.us">
    <title>SportsCenter</title>
    <sub-title>Championship Preview</sub-title>
    <desc>Live highlights, breaking news, and game analysis.</desc>
    <episode-num system="onscreen">S2026E12</episode-num>
    <live />
  </programme>
  <programme start="{t1}" stop="{t2}" channel="espn.us">
    <title>Monday Night Countdown</title>
    <desc>Pre-game coverage from the stadium.</desc>
    <new />
  </programme>
  <programme start="{t0}" stop="{t1}" channel="cnn.us">
    <title>World News Tonight</title>
    <desc>Top stories from around the globe.</desc>
    <live />
  </programme>
  <programme start="{t0}" stop="{t2}" channel="hbo.east.us">
    <title>Feature Presentation</title>
    <sub-title>Director's Cut</sub-title>
    <desc>Acclaimed primetime movie event.</desc>
  </programme>
</tv>
""".encode("utf-8")
    epg = api_upload("/api/v1/epg/sources/upload", "file", "demo-guide.xml", sample_xml, {"name": "Demo XMLTV Guide"}, token)
    print(f"Uploaded Demo XMLTV EPG ({epg['id']}): {epg['stats']}")

    # 3. Create UFC PPV AED profile
    aed_prof = api_json("POST", "/api/v1/aed/profiles", {
        "name": "Demo UFC PPV Regex",
        "mode": "regex_only",
        "channel_name_regex": r"(?P<league>UFC\s+\d+):\s+(?P<team1>.+?)\s+vs\s+(?P<team2>.+?)\s+\((?P<time>[^)]+)\)",
        "default_duration_m": 180,
        "timezone": "America/New_York",
        "title_template": "{{league}}: {{team1}} vs {{team2}}",
        "desc_template": "Main Card PPV — {{team1}} vs {{team2}}",
        "fallback_title": "No Event Scheduled",
        "fallback_desc": "Check back later for upcoming live PPV events.",
    }, token)
    print(f"Created AED profile: {aed_prof['name']}")

    # 4. Create curated layout, groups, auto-map EPG, assign AED to PPV channel, and assign to admin
    lay = api_json("POST", "/api/v1/layouts", {
        "name": "Demo Curated Lineup",
        "description": "Sample layout showcasing M3U, XMLTV, Two-Line Titles & AED PPV",
        "epg_days_past": 1,
        "epg_days_future": 7,
    }, token)
    layout_id = lay["id"]

    api_json("PATCH", f"/api/v1/layouts/{layout_id}", {
        "epg_format_config": {
            "two_line_title": True,
            "title_template": "{{title}}",
            "second_line_template": "{{episode_num}} - {{sub_title}}",
            "prepend_live_tag": True,
            "prepend_new_tag": True,
        }
    }, token)

    grp_live = api_json("POST", f"/api/v1/layouts/{layout_id}/groups", {"name": "Featured Live TV", "starting_number": 100}, token)
    grp_ppv = api_json("POST", f"/api/v1/layouts/{layout_id}/groups", {"name": "Live PPV (AED)", "starting_number": 500}, token)

    prov_chans = api_json("GET", f"/api/v1/sources/{source_id}/channels?limit=50", token=token)["channels"]
    live_ids = [c["id"] for c in prov_chans if "PPV" not in c["raw_name"]]
    ppv_ids = [c["id"] for c in prov_chans if "PPV" in c["raw_name"]]

    api_json("POST", f"/api/v1/layouts/{layout_id}/channels/bulk-add", {"group_id": grp_live["id"], "provider_channel_ids": live_ids}, token)
    api_json("POST", f"/api/v1/layouts/{layout_id}/channels/bulk-add", {"group_id": grp_ppv["id"], "provider_channel_ids": ppv_ids}, token)

    # Clean tags & renumber live group
    api_json("PATCH", f"/api/v1/layouts/{layout_id}/channels/bulk-edit", {
        "dry_run": False,
        "group_id": grp_live["id"],
        "format_rules": [{"type": "strip_tags"}, {"type": "trim"}],
        "auto_renumber": True,
        "start_number": 100,
        "number_step": 1,
    }, token)

    # Auto-map standard EPG & assign AED to PPV channel
    am = api_json("POST", f"/api/v1/layouts/{layout_id}/epg/auto-map", {"overwrite_unlocked": False}, token)
    print(f"EPG Auto-Map: {am}")

    ppv_layout_chans = api_json("GET", f"/api/v1/layouts/{layout_id}/channels?group_id={grp_ppv['id']}", token=token)["channels"]
    for ch in ppv_layout_chans:
        api_json("PATCH", f"/api/v1/layouts/{layout_id}/channels/{ch['id']}", {"aed_profile_id": aed_prof["id"]}, token)
    aed_stats = api_json("POST", f"/api/v1/layouts/{layout_id}/aed/run", {}, token)
    print(f"AED Sync: {aed_stats}")

    # Assign layout to admin so XC player_api.php works immediately!
    api_json("PUT", f"/api/v1/users/{admin_id}/layouts", {"layout_id": layout_id, "is_primary_xc": True, "proxy_streams": False}, token)
    print("\nDemo seed complete! Open http://localhost:3000 to inspect your curated layout & XC Quick-Connect URLs.")


if __name__ == "__main__":
    try:
        main()
    except urllib.error.HTTPError as e:
        print(f"HTTP Error {e.code}: {e.read().decode('utf-8', errors='replace')}", file=sys.stderr)
        sys.exit(1)
