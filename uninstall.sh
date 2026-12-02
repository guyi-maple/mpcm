#!/bin/sh
set -eu

bin_dir="$HOME/.local/bin"
skill_dir="$HOME/.agent/skills/mpcm"

rm -f "$bin_dir/mpcm" "$bin_dir/mpcm-view"
rm -rf "$skill_dir"
echo "Removed mpcm, mpcm-view, and $skill_dir"
