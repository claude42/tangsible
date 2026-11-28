#!/bin/bash
# Copy a release from Forgejo to the GitHub mirror by hand: the same thing the
# last step of .forgejo/workflows/release.yml does, for when that step failed
# (an expired GH_MIRROR_TOKEN, say) and re-running the job is no use - its
# GoReleaser step would fail at the apt upload of a version that already exists.
#
#   GH_TOKEN=<github token> scripts/mirror-release.sh v0.6.0
#
# The token needs Contents: Read and write on the GitHub repository. Needs gh,
# curl and python3. Safe to run again: the release is created only if missing
# and the files are uploaded with --clobber.
#
# Overridable: FORGEJO (base URL), FORGEJO_REPO (owner/name), GITHUB_REPO.
set -eu

tag=${1:?usage: GH_TOKEN=... $0 vX.Y.Z}
forgejo=${FORGEJO:-https://code.aw.net}
forgejo_repo=${FORGEJO_REPO:-claude/tangsible}
github_repo=${GITHUB_REPO:-claude42/tangsible}

: "${GH_TOKEN:?set GH_TOKEN to a GitHub token with Contents: Read and write}"
for tool in gh curl python3; do
	command -v "$tool" >/dev/null || { echo "$tool not found on PATH" >&2; exit 1; }
done
# Forgejo's own token must not leak into gh, which would try it on github.com.
unset GITHUB_TOKEN
export GH_HOST=github.com GH_TOKEN

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "==> checking the token against $github_repo"
if ! gh api "repos/$github_repo" --jq .permissions.push 2>"$work/err" | grep -qx true; then
	echo "the token cannot push to $github_repo:" >&2
	cat "$work/err" >&2 || true
	exit 1
fi

echo "==> reading $tag from $forgejo"
curl -fsSL "$forgejo/api/v1/repos/$forgejo_repo/releases/tags/$tag" -o "$work/release.json"
python3 - "$work" <<'PY'
import json, sys
work = sys.argv[1]
rel = json.load(open(work + "/release.json"))
open(work + "/notes.md", "w").write(rel.get("body") or "")
with open(work + "/assets.tsv", "w") as f:
    for a in rel.get("assets", []):
        f.write("%s\t%s\n" % (a["name"], a["browser_download_url"]))
PY
[ -s "$work/assets.tsv" ] || { echo "release $tag on Forgejo has no assets" >&2; exit 1; }

mkdir "$work/assets"
while IFS=$'\t' read -r name url; do
	echo "    downloading $name"
	curl -fsSL "$url" -o "$work/assets/$name"
done <"$work/assets.tsv"

echo "==> release $tag on $github_repo"
if gh release view "$tag" --repo "$github_repo" >/dev/null 2>&1; then
	echo "    exists, only uploading files"
else
	gh release create "$tag" --repo "$github_repo" --title "$tag" --notes-file "$work/notes.md"
fi
gh release upload "$tag" --repo "$github_repo" --clobber "$work"/assets/*

echo "==> done: $(gh release view "$tag" --repo "$github_repo" --json url,assets --jq '.url + " (" + (.assets | length | tostring) + " files)"')"
