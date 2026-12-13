"""Create immutable application update assets from framework-dependent publishes."""
import hashlib
import json
import re
import sys
import zipfile
from datetime import datetime, timezone
from pathlib import Path

REQUIRED_EXTENSION_FILES = {"manifest.json", "background.js", "site-sync.js", "popup.html", "popup.js", "floating.js", "newtab.html", "newtab.js", "newtab.css"}

revision = sys.argv[1]
if not re.fullmatch(r"[a-f0-9]{40}", revision):
    raise SystemExit("Expected full Git commit SHA")
root = Path("publish/application")
assets = root / "assets"
assets.mkdir(parents=True, exist_ok=True)
manifest = {"revision": revision, "runtime": "net10.0", "publishedAt": datetime.now(timezone.utc).isoformat(), "packages": {}}
for rid in ("linux-x64", "linux-arm64"):
    source = root / rid
    for required in ("NestHub.Api.dll", "NestHub.Api.runtimeconfig.json", "wwwroot/index.html", "wwwroot/downloads/nesthub-extension.zip"):
        if not (source / required).is_file():
            raise SystemExit(f"Missing packaged file: {source / required}")
    index_html = (source / "wwwroot/index.html").read_text(encoding="utf-8")
    entry_match = re.search(r"/assets/index-[^\"']+\.js", index_html)
    if not entry_match or not (source / "wwwroot" / entry_match.group(0).lstrip("/")).is_file():
        raise SystemExit(f"Missing referenced frontend entry bundle in {source / 'wwwroot'}")
    ext_zip = source / "wwwroot/downloads/nesthub-extension.zip"
    with zipfile.ZipFile(ext_zip, "r") as ext_archive:
        missing_ext = REQUIRED_EXTENSION_FILES - set(ext_archive.namelist())
        if missing_ext:
            raise SystemExit(f"Extension archive missing required files ({rid}): {sorted(missing_ext)}")
    target = assets / f"nesthub-{rid}.zip"
    with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as archive:
        for file in sorted(source.rglob("*")):
            if file.is_file() and "AppData" not in file.relative_to(source).parts:
                archive.write(file, file.relative_to(source).as_posix())
    with target.open("rb") as fh:
        digest = hashlib.file_digest(fh, "sha256").hexdigest()
    manifest["packages"][rid] = {"url": f"https://github.com/sunnyfancore/NestHub/releases/download/app-{revision}/{target.name}", "sha256": digest, "size": target.stat().st_size}
(assets / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
