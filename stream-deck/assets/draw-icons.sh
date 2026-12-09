#!/bin/sh
# Draws the plugin's icons: SVGs for the action list, category and key, and
# the PNGs Elgato wants for the plugin icon (rendered with rsvg-convert from
# assets/plugin-icon.svg). Run from stream-deck/ after changing the glyph;
# the output is committed.
set -eu
cd "$(dirname "$0")/.."
D=io.github.ackermannm.acoustic-bot.sdPlugin/imgs
mkdir -p "$D"

# A speaker with two sound waves, on a 24-unit grid.
G='<path d="M3.5 9h4l5-4v14l-5-4h-4z" fill="#fff"/><path d="M16 8.5a5 5 0 0 1 0 7M18.5 6a8.5 8.5 0 0 1 0 12" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round"/>'

printf '<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24">%s</svg>\n' "$G" >"$D/play-sound.svg"
printf '<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 24 24">%s</svg>\n' "$G" >"$D/category.svg"
# The key: the glyph above the title, which sits at the bottom.
printf '<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144"><rect width="144" height="144" fill="#2a1f5c"/><g transform="translate(40 14) scale(2.7)">%s</g></svg>\n' "$G" >"$D/play-sound-key.svg"
printf '<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 512 512"><rect width="512" height="512" rx="96" fill="#5b3fd1"/><g transform="translate(64 64) scale(16)">%s</g></svg>\n' "$G" >assets/plugin-icon.svg
rsvg-convert -w 256 -h 256 assets/plugin-icon.svg -o "$D/plugin.png"
rsvg-convert -w 512 -h 512 assets/plugin-icon.svg -o "$D/plugin@2x.png"
