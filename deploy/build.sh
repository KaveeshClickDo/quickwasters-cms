#!/bin/sh
# Builds the CMS program for the server, one static Linux file, from the folder it runs in (a copy of the repo):
#
#   deploy/build.sh OUT
#
# The deploy (deploy/deploy.sh) and CI both build it this way, so one commit built with one Go version gives the same
# bytes on any computer, and a build CI publishes can be checked against one made here. No file paths go into the
# program (-trimpath), and no git details either (-buildvcs=false): those depend on how the copy of the repo was made.
set -eu
if [ "$#" -ne 1 ]; then
	echo "usage: deploy/build.sh OUT" >&2
	exit 2
fi
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$1" .
