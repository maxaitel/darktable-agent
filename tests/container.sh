#!/usr/bin/env bash
# A separate Compose project keeps the user's login, photos and catalog untouched.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp="$(mktemp -d)"
project="dt-test-$(basename "$tmp" | tr '[:upper:]' '[:lower:]' | tr -cd a-z0-9)"
export DT_PORT=0 DT_FRONTEND_ORIGIN=http://localhost:5173 COMPOSE_DISABLE_ENV_FILE=1
unset COMPOSE_FILE COMPOSE_PROFILES
# Ignore a deployment's COMPOSE_FILE and the real gateway's fixed port.
compose() { docker compose -p "$project" -f compose.yaml "$@"; }
cleanup() {
  compose down --volumes --rmi local >/dev/null
  rm -rf "$tmp"
}
trap cleanup EXIT
compose up -d --build --wait --wait-timeout 90
editor() { compose exec -T editor "$@"; }
base="http://$(compose port editor 8080)/api"
curl --retry 6 --retry-connrefused -fsS "${base%/api}/healthz" | grep -q '^ok$'
editor sh -ec '
  test "$(id -u)" != 0
  for cmd in dt darktable-cli codex bash bwrap node curl file cmp diff rg xmllint; do command -v "$cmd"; done
  python3 -c "import numpy, scipy, PIL"
'
editor python3 - <<'PY'
import json, subprocess
with subprocess.Popen(["codex", "app-server", "--stdio"], stdin=subprocess.PIPE,
                      stdout=subprocess.PIPE, text=True) as server:
    def send(method, params, ident=None):
        packet = dict(method=method, params=params)
        if ident is not None:
            packet["id"] = ident
        print(json.dumps(packet), file=server.stdin, flush=True)
        if ident is not None:
            for line in server.stdout:
                msg = json.loads(line)
                if msg.get("id") == ident and "method" not in msg:
                    return msg["result"]
            raise RuntimeError("app-server closed before replying")
    send("initialize", {"clientInfo": {"name": "dt_test", "version": "1"}}, 1)
    send("initialized", {})
    thread = send("thread/start", {"ephemeral": True, "config": {
        "mcp_servers.dt.args": ["mcp", "--grade", "7"]
    }}, 2)
    assert thread["approvalPolicy"] == "never", thread["approvalPolicy"]
    assert thread["sandbox"]["type"] == "readOnly", thread["sandbox"]
    assert thread["reasoningEffort"] == "max", thread["reasoningEffort"]
    help_result = send("mcpServer/tool/call", {"threadId": thread["thread"]["id"],
                       "server": "dt", "tool": "dt_help", "arguments": {}}, 3)
    actions = help_result["content"][0]["text"]
    assert "module_set " in actions and "image_remove " not in actions and "export " not in actions
    server.communicate(timeout=15)
PY
if [[ -z "${DT_TEST_RAW:-}" ]]; then
  DT_TEST_RAW="$tmp/test.png"
  editor python3 -c 'from PIL import Image; import sys; Image.new("RGB", (320,240), (40,90,130)).save(sys.stdout.buffer, "PNG")' > "$DT_TEST_RAW"
fi
curl -fsS "${base%/api}/" | grep -q '<title>Darkroom</title>'
curl -fsS "${base%/api}/assets/third-party-notices.txt" > "$tmp/notices"
grep -q 'Geist Project Authors' "$tmp/notices"
curl -fsS "$base/account" | grep -q '"account":null'
test "$(curl -sS -o /dev/null -w "%{http_code}" -H 'Origin: https://untrusted.example' -X POST "$base/login")" = 403
curl -fsS -H "Origin: $DT_FRONTEND_ORIGIN" -F "file=@$DT_TEST_RAW" "$base/photos" > "$tmp/photo.json"
id="$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["id"])' "$tmp/photo.json")"
url="$base/photos/$id"
test "$(curl -fsS "$url/run")" = null
editor sh -ec 'test -r "/work/$1"/source/photo.*' sh "$id"
test "$(curl -sS -o /dev/null -w "%{http_code}" -d '{"prompt":"test"}' "$url/turns")" = 401
curl -fsS "$url/preview?size=512" > "$tmp/before.jpg"
curl -fsS -d '{"action":"exposure","ev":0.5}' "$url/edits" >/dev/null
curl -fsS "$url/preview?size=512" > "$tmp/after.jpg"
if cmp -s "$tmp/before.jpg" "$tmp/after.jpg"; then echo "Exposure did not change the preview" >&2; exit 1; fi
curl -fsS -d '{"action":"exposure","grade":0,"ev":-0.8}' "$url/edits" >/dev/null
curl -fsS "$url/preview?size=512" > "$tmp/second.jpg"
if cmp -s "$tmp/before.jpg" "$tmp/second.jpg"; then echo "Second grade missing" >&2; exit 1; fi
# No full-size or thumbnail requests yet. Both grades should warm on their own.
editor python3 - "$id" <<'PY'
import json, os, sys, time
from pathlib import Path
from PIL import Image
root = Path(os.environ["DT_HOME"], "web")
pid = sys.argv[1]
grades = json.loads((root / (pid + ".json")).read_text())["grades"]
assert len(grades) == 3
deadline = time.monotonic() + 180
for grade in grades[1:]:
    name = f"{pid}-{grade['imgid']}.jpg"
    for folder in ("thumbs", "fullsize"):
        path = root / folder / name
        while not path.exists() and time.monotonic() < deadline:
            time.sleep(0.2)
        with Image.open(path) as im:
            assert im.format == "JPEG"
            if folder == "thumbs":
                assert max(im.size) <= 640
            im.verify()
PY
compose up -d --force-recreate --no-build --wait --wait-timeout 90
base="http://$(compose port editor 8080)/api"
curl --retry 6 --retry-connrefused -fsS "${base%/api}/healthz" | grep -q '^ok$'
curl -fsS "$base/photos" | grep -q "$id"
url="$base/photos/$id"
curl -fsS "$url" | python3 -c 'import json,sys; p=json.load(sys.stdin); assert len(p["grades"]) == 3 and p["currentGrade"] == 2'
for spec in '0 before' '1 after' '2 second'; do
  read -r grade expected <<< "$spec"
  curl -fsS "$url/preview?size=512&grade=$grade" > "$tmp/render.jpg"
  cmp "$tmp/$expected.jpg" "$tmp/render.jpg"
done
test "$(curl -sS -o /dev/null -w "%{http_code}" "$url/preview?grade=3")" = 400
curl -fsS "$url/export.jpg?grade=1" > "$tmp/output.jpg"
curl -fsS "$url/preview?grade=1" > "$tmp/view.jpg"
cmp "$tmp/output.jpg" "$tmp/view.jpg"
# Exercise publication on the isolated test library. An older grade stays
# pinned, and unpublishing must withdraw both page and direct JPEG.
python3 - "$base" "$id" "$tmp/output.jpg" <<'PY'
import json, sys, urllib.request, urllib.error
from pathlib import Path
api, pid, filename = sys.argv[1:]
page = api.removesuffix("/api") + "/air"
def change(**data):
    request = urllib.request.Request(api + "/portfolios", json.dumps(dict(slug="air", **data)).encode())
    return json.load(urllib.request.urlopen(request, timeout=15))
def missing(url):
    try:
        urllib.request.urlopen(url, timeout=15)
    except urllib.error.HTTPError as error:
        assert error.code == 404
        return
    raise AssertionError("unpublished resource is accessible")
args = dict(action="save", title="Air", items=[dict(photoId=pid, grade=1)])
draft = change(**args)
missing(page)
live = change(**args, revision=draft["revision"], published=True)
link = "/air/images/" + live["items"][0]["file"]
html = urllib.request.urlopen(page, timeout=15).read().decode()
assert link in html and pid not in html and "/api/" not in html
image = api.removesuffix("/api") + link
assert urllib.request.urlopen(image, timeout=15).read() == Path(filename).read_bytes()
change(action="unpublish", revision=live["revision"])
missing(page)
missing(image)
print("Portfolio publication and revocation passed.")
PY
test "$(curl -sS -o /dev/null -w "%{http_code}" "$url/export.zip?grade=3")" = 400
curl -fsS "$url/export.zip?grade=1" > "$tmp/output.zip"
# Reopen the selected older grade in an independent catalog. Both the
# camera file and the rendering of its exported history must match.
editor sh -ec 'cat > /tmp/output.zip' < "$tmp/output.zip"
editor python3 - "$id" <<'PY' > "$tmp/restored.jpg"
import filecmp, json, os, subprocess, sys, tempfile, zipfile
from pathlib import Path
def dt(*args):
    return json.loads(subprocess.check_output(["dt", *args]))
with tempfile.TemporaryDirectory() as temp, zipfile.ZipFile("/tmp/output.zip") as archive:
    os.environ["DT_HOME"] = temp + "/catalog"
    name, sidecar = archive.namelist()
    assert Path(name).name == name and sidecar == name + ".xmp"
    original = archive.extract(name, temp)
    source, = Path("/work", sys.argv[1], "source").glob("photo.*")
    assert filecmp.cmp(source, original, shallow=False)
    xmp = archive.extract(sidecar, temp)
    try:
        image = dt("open", original)
        grade = dt("--id", str(image["imgid"]), "xmp_import", "path=" + xmp)
        dt("--id", str(grade["imgid"]), "preview", "width=512", "height=512",
           "quality=91", "path=" + temp + "/restored.jpg")
        sys.stdout.buffer.write(Path(temp, "restored.jpg").read_bytes())
    finally:
        dt("stop")
PY
cmp "$tmp/after.jpg" "$tmp/restored.jpg"
curl -fsS -d '{"action":"undo"}' "$url/edits" >/dev/null
curl -fsS "$url/preview?size=512" > "$tmp/undo.jpg"
cmp "$tmp/before.jpg" "$tmp/undo.jpg"
curl -fsS "$url/preview?size=512&grade=2" > "$tmp/render.jpg"
cmp "$tmp/second.jpg" "$tmp/render.jpg"
editor python3 -c 'import sys; from PIL import Image; im=Image.open(sys.stdin.buffer); im.load(); assert im.format=="JPEG"; print(im.size)' < "$tmp/output.jpg"
echo "Container checks passed."
