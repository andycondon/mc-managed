#!/bin/sh
# Installs the programs that the line "programs=" names, from the newest release
# of mc-managed, into ~/.local/bin. None is put there until all are downloaded and
# match the release's checksums, and when one can't be put there, those already
# replaced are put back. install-mcplay.sh and install-mcsctl.sh differ
# only in that line, since each is piped into sh by itself: change them together.
#
# MC_MANAGED_RELEASE gives another address for the release's files, for a
# stand-in release.
#
# All that runs is in functions, and the last line calls main, so a script that
# was cut off does nothing.

# fail says why nothing was installed, and ends the script.
fail() {
	echo "install: couldn't install $names: $1. Nothing was changed." >&2
	exit 1
}

# download puts a file of the release in the stage. It gives up on a server that
# it can't connect to in 30 seconds, or that sends nothing for 60.
download() {
	curl -fsSL --connect-timeout 30 --speed-limit 1 --speed-time 60 -o "$stage/$1" "$base/$1"
}

# put_back undoes the renames of the programs in "placed", with the older ones
# that are kept in the stage. It leaves in "stuck" those it couldn't undo.
put_back() {
	stuck=''
	for program in $placed; do
		if [ -e "$stage/$program.older" ] || [ -L "$stage/$program.older" ]; then
			mv -f "$stage/$program.older" "$bin/$program" || stuck="$stuck $program"
		else
			rm -f "$bin/$program" || stuck="$stuck $program"
		fi
	done
}

main() {
	set -u
	programs='mcsctl mcplay'
	base=${MC_MANAGED_RELEASE:-https://github.com/andycondon/mc-managed/releases/latest/download}

	names=''
	for program in $programs; do
		names="${names:+$names and }$program"
	done

	os=$(uname -s)
	[ "$os" = Darwin ] || fail "this is $os, not a Mac"
	machine=$(uname -m)
	case $machine in
	arm64) chip=arm64 ;;
	x86_64)
		# A terminal run through Rosetta on an Apple chip says it is Intel.
		chip=amd64
		[ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" != 1 ] || chip=arm64
		;;
	*) fail "there is no build for a $machine chip" ;;
	esac

	bin=$HOME/.local/bin
	mkdir -p "$bin" || fail "can't make the folder $bin"
	# A folder with a program's name would stop its rename, after others were made.
	for program in $programs; do
		[ ! -d "$bin/$program" ] || fail "$bin/$program is a folder, so move it away and try again"
	done

	# The stage is in the same folder, so that each program is renamed into place
	# and one that is running is never written over.
	stage=''
	trap '[ -z "$stage" ] || rm -rf "$stage"' EXIT
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 143' TERM
	stage=$(mktemp -d "$bin/.mc-managed.XXXXXX") || fail "can't write to $bin"

	download checksums.txt || fail "the download of the release's checksums failed"
	for program in $programs; do
		file=$program-darwin-$chip
		download "$file" || fail "the download of $program failed"
		want=$(awk -v file="$file" 'NF == 2 && $2 == file { lines++; sum = $1 } END { if (lines == 1) print sum }' "$stage/checksums.txt")
		[ -n "$want" ] || fail "the release doesn't have one checksum for $program ($file)"
		got=$(shasum -a 256 "$stage/$file")
		[ "${got%% *}" = "$want" ] || fail "the download of $program doesn't match the release's checksum"
		chmod 755 "$stage/$file" || fail "can't make $program a program that runs"
	done

	# From here on the script finishes what it began.
	trap '' HUP INT TERM
	# Each older program is kept by a second name, so that it can be put back. A
	# copy of a locked file would be locked too, and stop the stage's removal.
	for program in $programs; do
		[ -e "$bin/$program" ] || [ -L "$bin/$program" ] || continue
		ln -P "$bin/$program" "$stage/$program.older" || fail "can't replace $bin/$program"
	done

	placed=''
	for program in $programs; do
		if ! mv -f "$stage/$program-darwin-$chip" "$bin/$program"; then
			failed=$program
			put_back
			[ -z "$stuck" ] || {
				echo "install: couldn't install $failed in $bin, and couldn't put back what was there, so these are now new:$stuck. Run this again." >&2
				exit 1
			}
			fail "can't put $failed in $bin"
		fi
		placed="$placed $program"
	done
	echo "Installed $names in $bin."

	case ":$PATH:" in
	*":$bin:"* | *":$bin/:"*) return ;;
	esac
	shell=${SHELL:-}
	case ${shell##*/} in
	zsh) startup='~/.zprofile' ;;
	bash)
		# A login bash reads only the first of these that there is.
		startup='~/.bash_profile'
		for file in .bash_profile .bash_login .profile; do
			[ -e "$HOME/$file" ] || continue
			startup="~/$file"
			break
		done
		;;
	*)
		echo "$bin isn't on your PATH. Add it to the PATH in your shell's startup file, then open a new terminal."
		return
		;;
	esac
	echo "$bin isn't on your PATH. Add this line to $startup, then open a new terminal:"
	echo
	echo '  export PATH="$HOME/.local/bin:$PATH"'
}

main
