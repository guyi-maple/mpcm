#!/bin/sh
set -eu

case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) echo 'On Windows, run uninstall.ps1 in PowerShell (see README.md).' >&2; exit 1 ;;
esac

bin_dir="$HOME/.local/bin"
skill_dir="$HOME/.agents/skills/mpcm"

rm -f "$bin_dir/mpcm" "$bin_dir/mpcm-view"
rm -rf "$skill_dir"
echo "Removed mpcm and $skill_dir"
