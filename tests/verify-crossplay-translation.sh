#!/usr/bin/env bash
set -eu
umask 077
exec timeout -k 10s 600s python3 -I -B "$(dirname "$0")/crossplay-translation/poc.py" "$@"
