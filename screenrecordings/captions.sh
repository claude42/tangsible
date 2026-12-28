#!/bin/bash
# captions.sh in.gif captions-file out.gif
# Adds a strip below the video and writes a caption into it for each line of
# the captions file ("start end text", seconds; # starts a comment). The
# terminal itself is never covered.
set -eu
in=$1 file=$2 out=$3
font=/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf
strip=72
fontsize=26
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

filter="pad=iw:ih+$strip:0:0:color=black"
n=0
while read -r start end text; do
	case "$start" in '' | '#'*) continue ;; esac
	n=$((n + 1))
	# the text goes through a file: no quoting of colons, quotes or commas
	printf '%s' "$text" >"$tmp/$n.txt"
	filter="$filter,drawtext=fontfile=$font:textfile=$tmp/$n.txt:fontsize=$fontsize:fontcolor=white:x=(w-text_w)/2:y=h-$strip+($strip-text_h)/2:enable='between(t,$start,$end)'"
done <"$file"

ffmpeg -v error -y -i "$in" -filter_complex "[0:v]$filter,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle" "$out"
