#!/bin/sh
# What every program of testenv.Programs is a link to.
dir=${0%/*}

# awaits returns once a file is there, and ends the program with the directory of its test:
# one that outlives what started it has nobody left to end it.
awaits() {
	while [ ! -e "$1" ]; do
		[ -d "$dir" ] || exit 1
		/bin/sleep 0.05
	done
}

. "$dir/${0##*/}.body"
