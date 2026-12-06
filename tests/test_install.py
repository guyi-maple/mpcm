#!/usr/bin/env python3
"""隔离验证发布选择和校验；替身阻止安装脚本写入真实用户目录。"""
import hashlib
import io
import json
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tarfile
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "install.sh"
ARCHIVE = "mpcm-linux-amd64.tar.gz"
BASE = "https://github.com/guyi-maple/mpcm/releases/download/"


def release(tag, date, *, prerelease=False, assets=True):
    items = [{"name": name, "state": "uploaded", "browser_download_url": BASE + tag + "/" + name}
             for name in (ARCHIVE, "SHA256SUMS")] if assets else []
    return {"tag_name": tag, "published_at": date, "draft": False,
            "prerelease": prerelease, "assets": items}


class InstallerTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.fixture = self.root / "fixtures"
        self.fixture.mkdir()
        self.log = self.root / "calls"
        with tarfile.open(self.fixture / ARCHIVE, "w:gz") as archive:
            for name, data in (("mpcm-linux-amd64/mpcm", b"binary"),
                               ("mpcm-linux-amd64/skill/SKILL.md", b"skill")):
                item = tarfile.TarInfo(name)
                item.size = len(data)
                archive.addfile(item, io.BytesIO(data))
        digest = hashlib.sha256((self.fixture / ARCHIVE).read_bytes()).hexdigest()
        (self.fixture / "SHA256SUMS").write_text(digest + "  " + ARCHIVE + "\n")
        self.write_mock("uname", '#!/bin/sh\ncase "$1" in -s) echo Linux;; -m) echo x86_64;; esac\n')
        # 所有目标目录安装动作都由替身截获，测试不修改真实 HOME。
        for cmd in ("install", "cp", "mkdir"):
            self.write_mock(cmd, '#!/bin/sh\nprintf "%s\\n" "' + cmd + '" >> "$MPCM_TEST_LOG"\n')
        curl = '''import os, pathlib, shutil, sys, urllib.parse
args=sys.argv[1:]
url=next(x for x in args if x.startswith("https://"))
out=pathlib.Path(args[args.index("-o")+1]); root=pathlib.Path(os.environ["MPCM_TEST_FIXTURE"])
with open(os.environ["MPCM_TEST_LOG"],"a") as f:f.write(url+"\\n")
if "api.github.com" in url:
 page=urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)["page"][0]
 source=root/("page-"+page+".json")
else:
 source=root/urllib.parse.urlsplit(url).path.rsplit("/",1)[-1]
if not source.exists():sys.exit(22)
shutil.copyfile(source,out)
'''
        self.write_mock("curl", "#!/bin/sh\nexec " + shlex.quote(sys.executable) + " " + shlex.quote(str(self.root / "curl.py")) + ' "$@"\n')
        (self.root / "curl.py").write_text(curl)
        self.env = os.environ.copy()
        self.env.update(PATH=str(self.bin) + os.pathsep + self.env.get("PATH", ""),
                        MPCM_TEST_FIXTURE=str(self.fixture), MPCM_TEST_LOG=str(self.log))

    def write_mock(self, name, contents):
        path = self.bin / name
        path.write_text(contents)
        path.chmod(0o755)

    def run_installer(self):
        return subprocess.run(["sh", str(SCRIPT)], env=self.env, text=True,
                              capture_output=True, timeout=30)

    def test_selects_newest_stable_across_pages_and_matching_assets(self):
        first = [release("v1", "2025-01-01T00:00:00Z")]
        first += [{"draft": True, "prerelease": False}] * 99
        second = [release("v3-rc", "2026-03-01T00:00:00Z", prerelease=True),
                  release("v2", "2026-02-01T00:00:00Z")]
        (self.fixture / "page-1.json").write_text(json.dumps(first))
        (self.fixture / "page-2.json").write_text(json.dumps(second))
        result = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Latest release: v2", result.stdout)
        log = self.log.read_text()
        self.assertIn("page=2", log)
        self.assertIn(BASE + "v2/" + ARCHIVE, log)
        self.assertIn(BASE + "v2/SHA256SUMS", log)
        self.assertNotIn(BASE + "v3-rc/", log)
        self.assertIn("install\n", log)

    def test_newest_missing_asset_does_not_fallback(self):
        (self.fixture / "page-1.json").write_text(json.dumps([
            release("v1", "2025-01-01T00:00:00Z"),
            release("v2", "2026-01-01T00:00:00Z", assets=False)]))
        result = self.run_installer()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("v2", result.stderr)
        self.assertNotIn("install\n", self.log.read_text())

    def test_invalid_checksum_stops_before_installation(self):
        (self.fixture / "page-1.json").write_text(json.dumps([release("v1", "2025-01-01T00:00:00Z")]))
        (self.fixture / "SHA256SUMS").write_text("0" * 64 + "  " + ARCHIVE + "\n")
        result = self.run_installer()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("checksum mismatch", result.stderr)
        self.assertNotIn("install\n", self.log.read_text())

    def test_empty_or_invalid_list_is_an_error(self):
        for payload in ("[]", '{"message":"rate limited"}'):
            with self.subTest(payload=payload):
                (self.fixture / "page-1.json").write_text(payload)
                result = self.run_installer()
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("install\n", self.log.read_text())


if __name__ == "__main__":
    unittest.main()
