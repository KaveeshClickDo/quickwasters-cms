#!/usr/bin/env bash
# Builds the CMS for the server and deploys it. Run it from this repo, in Git Bash or any POSIX shell with git, Go
# and ssh:
#
#   deploy/deploy.sh [--dry-run] [COMMIT]   build COMMIT (default: origin/main, fetched first) and deploy it
#   deploy/deploy.sh --rollback             go back to the release before
#
# It builds a static Linux program from a clean copy of the commit (its migrations and page templates are inside it),
# with the commit's deploy/build.sh as CI builds it, and copies it to a new folder on the server,
# /srv/qw/cms/releases/<time>-<commit>/. The "current" link moves to it and the new program's migrations run
# (qw-cms migrate): if they fail, the link moves back and the running CMS was never touched. Then the service
# restarts, and /healthz must answer within 20 seconds, or the release before comes back. Migrations only go forward,
# so they stay after a rollback: each is written so the release before still works with it. The last 5 releases are
# kept.
#
# Settings: deploy/deploy.env (git leaves it out; deploy.env.example lists them) or the environment. --dry-run builds
# the program and prints what would run on the server, and changes nothing.
set -euo pipefail
cd "$(dirname "$0")/.."
if [ -f deploy/deploy.env ]; then
	. deploy/deploy.env
fi

dry=0 rollback=0 ref=origin/main
for arg in "$@"; do
	case "$arg" in
	--dry-run) dry=1 ;;
	--rollback) rollback=1 ;;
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

# Build from a clean copy of the commit, so nothing that isn't committed goes to the server, with the commit's own
# deploy/build.sh, as CI builds it (this checkout's, for a commit from before there was one).
out="$PWD/deploy/.build/quickwasters-cms"
mkdir -p deploy/.build
src=$(mktemp -d)
trap 'git worktree remove --force "$src" >/dev/null 2>&1 || rm -rf "$src"' EXIT
git worktree add -q --detach "$src" "$commit"
recipe="$src/deploy/build.sh"
[ -f "$recipe" ] || recipe="$PWD/deploy/build.sh"
(cd "$src" && sh "$recipe" "$out")
[ "$(head -c 4 "$out" | od -An -c | tr -d ' ')" = '177ELF' ] || { echo "deploy: the build isn't a Linux program" >&2; exit 3; }
echo "cms: built $(wc -c <"$out" | tr -d ' ') bytes"

if [ "$dry" = 1 ]; then
	echo "--- would upload the program to $BASE/releases/$rel/quickwasters-cms"
else
	on_host "set -e; mkdir -p $BASE/releases/$rel.part; cat >$BASE/releases/$rel.part/quickwasters-cms; chmod 755 $BASE/releases/$rel.part/quickwasters-cms; mv $BASE/releases/$rel.part $BASE/releases/$rel" <"$out"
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
