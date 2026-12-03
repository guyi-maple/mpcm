#!/bin/sh
set -eu

repo=https://github.com/guyi-maple/mpcm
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
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
archive="mpcm-${os}-${arch}.tar.gz"
echo "Detected ${os}/${arch}. Checking the latest release..."
# Resolve the release once so the archive and checksum come from the same release.
release=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$repo/releases/latest")
tag=${release##*/}
[ "$tag" != latest ] && [ -n "$tag" ] || { echo 'No release found' >&2; exit 1; }
echo "Latest release: $tag"
echo "Downloading $archive..."
curl --fail --show-error --location --progress-bar "$repo/releases/download/$tag/$archive" -o "$tmp/$archive"
echo 'Downloading SHA256SUMS...'
curl --fail --show-error --location --progress-bar "$repo/releases/download/$tag/SHA256SUMS" -o "$tmp/SHA256SUMS"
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
