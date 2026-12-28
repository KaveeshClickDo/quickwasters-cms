#!/usr/bin/env bash
# Builds the CMS for the server and deploys it. Run it from this repo, in Git Bash or any POSIX shell with git, Go
# and ssh:
#
#   deploy/deploy.sh [--dry-run] [--upload] [COMMIT]   build COMMIT (default: origin/main, fetched first) and deploy it
#   deploy/deploy.sh --rollback                        go back to the release before
#
# It builds a static Linux program from a clean copy of the commit (its migrations and page templates are inside it),
# with the commit's deploy/build.sh as CI builds it, and puts it in a new folder on the server,
# /srv/qw/cms/releases/<time>-<commit>/. The "current" link moves to it and the new program's migrations run
# (qw-cms migrate): if they fail, the link moves back and the running CMS was never touched. Then the service
# restarts, and /healthz must answer within 20 seconds, or the release before comes back. Migrations only go forward,
# so they stay after a rollback: each is written so the release before still works with it. The last 5 releases are
# kept.
#
# The program (about 23 MB) doesn't cross this PC's connection: CI puts its build of each commit of main on GitHub
# (the pre-release main-builds), with the Go version it was built with. The commit is built here with that Go
# version, and the server downloads CI's program, which goes on only if its sha256 is the same as this build's. If
# GitHub has no build of the commit (one that isn't on main, CI still running, a remote that isn't on GitHub), this PC
# can't build with that Go version, or the server can't download the program, it's sent from here instead, as
# --upload always does.
#
# Settings: deploy/deploy.env (git leaves it out; deploy.env.example lists them) or the environment. --dry-run builds
# the program and prints what would run on the server, and changes nothing.
set -euo pipefail
cd "$(dirname "$0")/.."
if [ -f deploy/deploy.env ]; then
	. deploy/deploy.env
fi

dry=0 rollback=0 upload=0 ref=origin/main
for arg in "$@"; do
	case "$arg" in
	--dry-run) dry=1 ;;
	--rollback) rollback=1 ;;
	--upload) upload=1 ;;
	-*) echo "deploy: unknown option $arg" >&2; exit 2 ;;
	*) ref=$arg ;;
	esac
done
: "${DEPLOY_HOST:?set DEPLOY_HOST in deploy/deploy.env}"
BASE=/srv/qw/cms

# on_host runs a command on the server: by ssh, or, to test these scripts, in a local container standing in for it
# (DEPLOY_STANDIN, the container's name).
on_host() {
	if [ -n "${DEPLOY_STANDIN:-}" ]; then
		MSYS_NO_PATHCONV=1 docker exec -i "$DEPLOY_STANDIN" sh -c "$1"
	else
		ssh -o BatchMode=yes "$DEPLOY_HOST" "$1"
	fi
}

# server runs a script, read from stdin, on the server; with --dry-run it prints the script instead.
server() {
	if [ "$dry" = 1 ]; then
		echo "--- would run on $DEPLOY_HOST:"
		cat
		echo "---"
	else
		on_host "sh -s"
	fi
}

# common starts every script the server runs: where things are, and the steps they share.
common() {
	echo "set -eu"
	echo "cd $BASE"
	cat <<'EOF'
point() { ln -sfn "$2" "$1.new" && mv -Tf "$1.new" "$1"; }    # moves a link in one step
release_of() { readlink "$1" 2>/dev/null || true; }
restart() { sudo -n /usr/bin/systemctl restart quickwasters-cms; }
# healthy: the CMS answers /healthz (it checks the database too) within 20 seconds.
healthy() {
	i=0
	while [ "$i" -lt 20 ]; do
		if curl -fs -o /dev/null --max-time 2 http://127.0.0.1:8090/healthz; then return 0; fi
		i=$((i + 1))
		sleep 1
	done
	return 1
}
EOF
}

# build_url COMMIT prints the address of CI's build of COMMIT on GitHub (on the pre-release main-builds), for the repo
# the origin remote names, or nothing when origin isn't a repo on GitHub.
build_url() {
	local remote repo
	remote=$(git remote get-url origin 2>/dev/null) || return 0
	case "$remote" in
	https://github.com/*) repo=${remote#https://github.com/} ;;
	git@github.com:*) repo=${remote#git@github.com:} ;;
	ssh://git@github.com/*) repo=${remote#ssh://git@github.com/} ;;
	*) return 0 ;;
	esac
	repo=${repo%/}
	repo=${repo%.git}
	case "$repo" in
	*[!A-Za-z0-9._/-]* | */*/* | /* | */) return 0 ;;
	?*/?*) printf 'https://github.com/%s/releases/download/main-builds/quickwasters-cms-%s\n' "$repo" "$1" ;;
	esac
}

# built_with URL prints the Go version CI built the program at URL with (the file beside it, URL.go-version), or
# nothing when GitHub has no such build.
built_with() {
	local v
	v=$(curl -fsSL --retry 2 --max-time 60 "$1.go-version" 2>/dev/null) || return 0
	case "$v" in
	go1.[0-9]*) ;;
	*) return 0 ;;
	esac
	case "$v" in
	*[!a-z0-9.]*) return 0 ;;
	esac
	printf '%s\n' "$v"
}

# sha256 FILE prints the sha256 of FILE.
sha256() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum -b "$1"; else shasum -a 256 -b "$1"; fi | cut -d' ' -f1
}

# download URL REL: on the server, downloads the program at URL to releases/REL.part/quickwasters-cms and prints its
# sha256. It fails if the server can't get it.
download() {
	{
		printf 'set -eu\ncd %s/releases\nURL=%s REL=%s\n' "$BASE" "$1" "$2"
		cat <<'EOF'
rm -rf "$REL.part"
mkdir "$REL.part"
curl -fsSL --retry 2 --max-time 600 -o "$REL.part/quickwasters-cms" "$URL"
chmod 755 "$REL.part/quickwasters-cms"
sha256sum -b "$REL.part/quickwasters-cms" | cut -d' ' -f1
EOF
	} | on_host "sh -s"
}

if [ "$rollback" = 1 ]; then
	echo "cms: back to the release before, on $DEPLOY_HOST"
	{
		common
		cat <<'EOF'
cur=$(release_of current) prev=$(release_of previous)
[ -n "$prev" ] || { echo "there's no release before to go back to" >&2; exit 3; }
point current "$prev"
restart
if healthy; then
	point previous "$cur"
	echo "cms: $prev is live again"
else
	echo "the release before didn't answer /healthz either: back to $cur" >&2
	point current "$cur"
	restart
	exit 4
fi
EOF
	} | server
	exit 0
fi

case "$ref" in origin/*) git fetch -q origin ;; esac
commit=$(git rev-parse --verify --quiet "$ref^{commit}") || { echo "deploy: there's no commit $ref" >&2; exit 2; }
short=$(git rev-parse --short=12 "$commit")
rel="$(date -u +%Y%m%d-%H%M%S)-$short"
echo "cms: $short ($(git log -1 --format=%s "$commit")) to $DEPLOY_HOST"

# CI's build of the commit on GitHub, and the Go version it was built with, unless --upload.
url="" gover=""
if [ "$upload" = 0 ]; then
	url=$(build_url "$commit")
	if [ -n "$url" ]; then
		gover=$(built_with "$url")
		if [ -z "$gover" ]; then
			echo "note: GitHub has no build of $short (it isn't on main, or CI hasn't finished), so the program goes from here" >&2
			url=""
		fi
	fi
fi

# Build from a clean copy of the commit, so nothing that isn't committed goes to the server, with the commit's own
# deploy/build.sh, as CI builds it (this checkout's, for a commit from before there was one), and with CI's Go
# version when the server is to download CI's build.
out="$PWD/deploy/.build/quickwasters-cms"
mkdir -p deploy/.build
src=$(mktemp -d)
trap 'git worktree remove --force "$src" >/dev/null 2>&1 || rm -rf "$src"' EXIT
git worktree add -q --detach "$src" "$commit"
recipe="$src/deploy/build.sh"
[ -f "$recipe" ] || recipe="$PWD/deploy/build.sh"
if [ -n "$gover" ] && ! (cd "$src" && GOTOOLCHAIN="$gover" sh "$recipe" "$out"); then
	echo "note: this PC couldn't build with $gover, CI's Go version, so it builds with its own and the program goes from here" >&2
	url="" gover=""
fi
if [ -z "$gover" ]; then
	(cd "$src" && sh "$recipe" "$out")
fi
[ "$(head -c 4 "$out" | od -An -c | tr -d ' ')" = '177ELF' ] || { echo "deploy: the build isn't a Linux program" >&2; exit 3; }
sum=$(sha256 "$out")
echo "cms: built $(wc -c <"$out" | tr -d ' ') bytes${gover:+ with $gover}, sha256 $sum"

if [ "$dry" = 1 ]; then
	if [ -n "$url" ]; then
		echo "--- would have the server download $url, keep it if its sha256 is this build's (or else stop),"
		echo "    or upload this build if the server can't get it, to $BASE/releases/$rel/quickwasters-cms"
	else
		echo "--- would upload the program to $BASE/releases/$rel/quickwasters-cms"
	fi
else
	sent=0
	if [ -n "$url" ]; then
		if got=$(download "$url" "$rel"); then
			if [ "$got" != "$sum" ]; then
				on_host "rm -rf $BASE/releases/$rel.part"
				echo "deploy: the program the server downloaded isn't the one built here (sha256 $got there, $sum here); nothing changed." >&2
				echo "deploy/deploy.sh --upload sends this build from here." >&2
				exit 5
			fi
			on_host "mv $BASE/releases/$rel.part $BASE/releases/$rel"
			echo "cms: downloaded by the server from GitHub, the same program as built here"
			sent=1
		else
			on_host "rm -rf $BASE/releases/$rel.part"
			echo "note: the server couldn't download $url, so the program goes from here" >&2
		fi
	fi
	if [ "$sent" = 0 ]; then
		on_host "set -e; mkdir -p $BASE/releases/$rel.part; cat >$BASE/releases/$rel.part/quickwasters-cms; chmod 755 $BASE/releases/$rel.part/quickwasters-cms; mv $BASE/releases/$rel.part $BASE/releases/$rel" <"$out"
	fi
fi

{
	common
	echo "REL=releases/$rel"
	cat <<'EOF'
prev=$(release_of current)
point current "$REL"
if ! sudo -n /usr/local/sbin/qw-cms migrate; then
	echo "the migrations failed: back to ${prev:-no release}; the running CMS wasn't touched" >&2
	if [ -n "$prev" ]; then point current "$prev"; else rm -f current; fi
	exit 3
fi
restart
if ! healthy; then
	echo "the new CMS didn't answer /healthz" >&2
	if [ -n "$prev" ]; then
		echo "back to $prev" >&2
		point current "$prev"
		restart
		if healthy; then echo "$prev is running again" >&2; fi
	fi
	exit 4
fi
if [ -n "$prev" ] && [ "$prev" != "$REL" ]; then point previous "$prev"; fi
# Keep the last 5 releases: the current one, the one before, and the 3 newest others.
cur=$(basename "$(release_of current)") before=$(basename "$(release_of previous)")
ls -1t releases | grep -v -x -e "$cur" -e "$before" | tail -n +4 | while read -r old; do rm -rf "releases/$old"; done
echo "cms: $REL is live"
EOF
} | server
