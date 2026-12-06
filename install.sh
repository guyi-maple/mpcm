#!/bin/sh
set -eu

api=https://api.github.com/repos/guyi-maple/mpcm/releases
echo 'Detecting operating system and architecture...'
case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  MINGW*|MSYS*|CYGWIN*) echo 'On Windows, download the graphical installer from GitHub Releases (see README.md).' >&2; exit 1 ;;
  *) echo "Unsupported operating system: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac
command -v curl >/dev/null || { echo 'curl is required' >&2; exit 1; }
command -v python3 >/dev/null || { echo 'python3 is required to read the GitHub Releases list' >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
archive="mpcm-${os}-${arch}.tar.gz"
echo "Detected ${os}/${arch}. Checking the latest release..."
# 按发布时间选最新正式版；分页读取，避免预发布或旧提交顺序影响选择。
page=1
while :; do
  if [ "$page" -gt 1000 ]; then
    echo 'GitHub Releases list exceeds the supported page limit' >&2
    exit 1
  fi
  if ! curl --fail --silent --show-error --location \
    -H 'Accept: application/vnd.github+json' \
    "$api?per_page=100&page=$page" -o "$tmp/releases-$page.json"; then
    echo 'Could not retrieve GitHub Releases; check network access and API rate limits' >&2
    exit 1
  fi
  count=$(python3 - "$tmp/releases-$page.json" <<'PY'
import json, sys
try:
    with open(sys.argv[1], encoding="utf-8") as stream:
        releases = json.load(stream)
    if not isinstance(releases, list):
        raise ValueError("expected a release array")
    print(len(releases))
except (OSError, ValueError) as exc:
    sys.exit("Invalid GitHub Releases response: " + str(exc))
PY
  )
  [ "$count" -eq 100 ] || break
  page=$((page + 1))
done

# 从同一发布记录选择平台包和校验文件，避免版本切换导致文件不匹配。
python3 - "$tmp" "$archive" "$page" > "$tmp/selection" <<'PY'
import datetime, json, pathlib, sys, urllib.parse

directory, archive, last_page = pathlib.Path(sys.argv[1]), sys.argv[2], int(sys.argv[3])
releases = []
for page in range(1, last_page + 1):
    with (directory / f"releases-{page}.json").open(encoding="utf-8") as stream:
        releases.extend(json.load(stream))
published = []
for release in releases:
    if not isinstance(release, dict) or release.get("draft") is not False or release.get("prerelease") is not False:
        continue
    timestamp = release.get("published_at")
    if not isinstance(timestamp, str) or not timestamp.endswith("Z"):
        continue
    try:
        published.append((datetime.datetime.strptime(timestamp, "%Y-%m-%dT%H:%M:%SZ"), release))
    except ValueError:
        continue
if not published:
    sys.exit("No published stable GitHub release found")
release = max(published, key=lambda item: item[0])[1]
tag = release.get("tag_name")
if not isinstance(tag, str) or not tag or any(ord(char) < 32 for char in tag):
    sys.exit("Latest release has an invalid tag")
assets = release.get("assets")
if not isinstance(assets, list):
    sys.exit("Latest release has no asset list")
urls = []
for name in (archive, "SHA256SUMS"):
    matches = [item for item in assets if isinstance(item, dict) and item.get("name") == name and item.get("state") == "uploaded"]
    if len(matches) != 1:
        sys.exit(f"Latest release {tag} does not have exactly one uploaded {name}")
    url = matches[0].get("browser_download_url")
    if not isinstance(url, str) or any(ord(char) < 32 for char in url):
        sys.exit(f"Latest release has an invalid download URL for {name}")
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme != "https" or parsed.netloc != "github.com" or not parsed.path.startswith("/guyi-maple/mpcm/releases/download/"):
        sys.exit(f"Latest release has an unexpected download URL for {name}")
    urls.append(url)
print(tag, *urls, sep="\n")
PY
tag=$(sed -n '1p' "$tmp/selection")
archive_url=$(sed -n '2p' "$tmp/selection")
checksums_url=$(sed -n '3p' "$tmp/selection")
echo "Latest release: $tag"
echo "Downloading $archive..."
curl --fail --show-error --location --progress-bar "$archive_url" -o "$tmp/$archive"
echo 'Downloading SHA256SUMS...'
curl --fail --show-error --location --progress-bar "$checksums_url" -o "$tmp/SHA256SUMS"
echo 'Verifying archive checksum...'
expected=$(awk -v file="$archive" '$2 == file {print $1}' "$tmp/SHA256SUMS")
[ -n "$expected" ] || { echo 'Archive checksum missing' >&2; exit 1; }
if command -v sha256sum >/dev/null; then
  actual=$(sha256sum "$tmp/$archive" | awk '{print $1}')
elif command -v shasum >/dev/null; then
  actual=$(shasum -a 256 "$tmp/$archive" | awk '{print $1}')
else
  echo 'sha256sum or shasum is required' >&2; exit 1
fi
[ "$expected" = "$actual" ] || { echo 'Archive checksum mismatch' >&2; exit 1; }
echo 'Extracting release archive...'
tar -xzf "$tmp/$archive" -C "$tmp"
package_dir="$tmp/mpcm-${os}-${arch}"
[ -f "$package_dir/skill/SKILL.md" ] || { echo 'Release does not contain the mpcm skill' >&2; exit 1; }
bin_dir="$HOME/.local/bin"
skill_dir="$HOME/.agents/skills/mpcm"
mkdir -p "$bin_dir" "$skill_dir"
echo "Installing CLI commands to $bin_dir..."
install -m 755 "$package_dir/mpcm" "$bin_dir/mpcm"
echo "Installing skill to $skill_dir..."
cp -R "$package_dir/skill/." "$skill_dir/"
echo "Installed $tag to $bin_dir and skill to $skill_dir"
case ":$PATH:" in *":$bin_dir:"*) ;; *) echo "Add $bin_dir to your PATH to run the commands by name." ;; esac
