#!/bin/sh
# Draws the plugin's icons: SVGs for the action list, category and keys, and
# the PNGs Elgato wants for the plugin icon (rendered with rsvg-convert from
# assets/plugin-icon.svg). Run from stream-deck/ after changing a glyph;
# the output is committed.
set -eu
cd "$(dirname "$0")/.."
D=io.github.ackermannm.acoustic-bot.sdPlugin/imgs
mkdir -p "$D"

# Glyphs on a 24-unit grid, white.
# A speaker, alone and with two sound waves.
SPEAKER='<path d="M3.5 9h4l5-4v14l-5-4h-4z" fill="#fff"/>'
S='fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round"'
G="$SPEAKER"'<path d="M16 8.5a5 5 0 0 1 0 7M18.5 6a8.5 8.5 0 0 1 0 12" '"$S"'/>'
STOP="$SPEAKER"'<path d="M16 9l5 6M21 9l-5 6" '"$S"'/>'
SKIP='<path d="M5 5.5l10 6.5-10 6.5z" fill="#fff"/><rect x="16.5" y="5.5" width="2.5" height="13" rx="1" fill="#fff"/>'
PAUSE='<rect x="6" y="5" width="4" height="14" rx="1" fill="#fff"/><rect x="14" y="5" width="4" height="14" rx="1" fill="#fff"/>'
RESUME='<path d="M7 5l12 7-12 7z" fill="#fff"/>'
VOLUP="$SPEAKER"'<path d="M15.5 12h6M18.5 9v6" '"$S"'/>'
VOLDOWN="$SPEAKER"'<path d="M15.5 12h6" '"$S"'/>'
NOTE='<path d="M9 17V6l10-2v11" '"$S"'/><circle cx="6.5" cy="17" r="2.5" fill="#fff"/><circle cx="16.5" cy="15" r="2.5" fill="#fff"/>'

# icon NAME GLYPH: the action list's icon.
icon() {
	printf '<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24">%s</svg>\n' "$2" >"$D/$1.svg"
}
# key NAME GLYPH: a key image, the glyph above the title, which sits at the bottom.
key() {
	printf '<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144"><rect width="144" height="144" fill="#2a1f5c"/><g transform="translate(40 14) scale(2.7)">%s</g></svg>\n' "$2" >"$D/$1.svg"
}

icon play-sound "$G"
key play-sound-key "$G"
icon stop-sounds "$STOP"
key stop-sounds-key "$STOP"
icon skip "$SKIP"
key skip-key "$SKIP"
# Pause/Resume's two states: 0 plays (press to pause), 1 is paused.
icon pause-resume "$PAUSE"
key pause-key "$PAUSE"
key resume-key "$RESUME"
icon volume-up "$VOLUP"
key volume-up-key "$VOLUP"
icon volume-down "$VOLDOWN"
key volume-down-key "$VOLDOWN"
icon now-playing "$NOTE"
# Now playing's title is long: a small note on top, the title in the middle.
printf '<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144"><rect width="144" height="144" fill="#2a1f5c"/><g transform="translate(57 6) scale(1.25)" opacity="0.6">%s</g></svg>\n' "$NOTE" >"$D/now-playing-key.svg"

printf '<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 24 24">%s</svg>\n' "$G" >"$D/category.svg"
printf '<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 512 512"><rect width="512" height="512" rx="96" fill="#5b3fd1"/><g transform="translate(64 64) scale(16)">%s</g></svg>\n' "$G" >assets/plugin-icon.svg
rsvg-convert -w 256 -h 256 assets/plugin-icon.svg -o "$D/plugin.png"
rsvg-convert -w 512 -h 512 assets/plugin-icon.svg -o "$D/plugin@2x.png"
