#!/usr/bin/env python3
"""Makes the install scripts that `mygo build` writes fall back to GitHub.

    python3 deploy/dl/install-fallback.py app/dist/*/install.sh app/dist/*/install.ps1

With updates.url = https://dl.paddock.ing/f (app/mygo.json), mygo's
install.sh and install.ps1 download everything from the mirror: the
manifest or SHA256SUMS of the latest release, then the archive or installer
they name, /f/<name>. This replaces the one function each script downloads
with (fetch in install.sh, Get-File in install.ps1) by one that, when the
mirror fails, downloads the same file from the GitHub release the mirror
copies: /f/<name> is the release of the version in the name (a delta's,
paddock-0.0.5-to-0.0.6-..., is 0.0.6's), or the latest one for a name
without a version (deploy/dl/src/index.js). What the scripts check is
unchanged: install.sh the Ed25519 signature of the archive, install.ps1
the SHA-256 of the installer in SHA256SUMS.

It fails when a script does not have the function as mygo writes it (a new
mygo), rather than upload a script without the fallback. A script already
patched is left as it is. Run it after `mygo build`, before uploading:
the SHA256SUMS that mygo build writes lists the scripts as they were, and
the release workflow makes SHA256SUMS anew from the uploaded files.
"""

import sys

MIRROR = "https://dl.paddock.ing/f/"
GITHUB = "https://github.com/ChengAoShen/Paddock/releases"
MARK = "dl.paddock.ing failed"

SH_OLD = """fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$1"
	else
		wget -qO- "$1"
	fi
}
"""

SH_NEW = """# fetch prints the file at $1. A file of Paddock's download mirror
# (dl.paddock.ing) that the mirror does not give is downloaded from the
# GitHub release it copies.
fetch() {
	_fetched="$(mktemp)" || return 1
	if fetch_once "$1" >"$_fetched"; then
		_status=0
	elif _alt="$(github_for "$1")" && [ -n "$_alt" ]; then
		echo "dl.paddock.ing failed: downloading from GitHub, $_alt" >&2
		if fetch_once "$_alt" >"$_fetched"; then _status=0; else _status=1; fi
	else
		_status=1
	fi
	[ "$_status" != 0 ] || cat "$_fetched"
	rm -f "$_fetched"
	return "$_status"
}

fetch_once() {
	if command -v curl >/dev/null 2>&1; then
		# Give up on a server that does not answer, or stops sending.
		curl -fsSL --connect-timeout 15 --speed-limit 1024 --speed-time 60 "$1"
	else
		wget -qO- -T 60 "$1"
	fi
}

# github_for prints the address on GitHub of the mirror's file $1:
# /f/<name> is the file of the release of the version in its name (a
# delta's is the version it goes to), else of the latest release.
github_for() {
	case "$1" in
	MIRROR*) _file="${1#MIRROR}" ;;
	*) return 0 ;;
	esac
	_v="$(printf '%s\\n' "$_file" | sed -nE 's/.*-to-([0-9]+\\.[0-9]+\\.[0-9]+(-(alpha|beta|rc)[.0-9]*)?)-.*/\\1/p')"
	[ -n "$_v" ] || _v="$(printf '%s\\n' "$_file" | sed -nE 's/^([^0-9]*[-_])?([0-9]+\\.[0-9]+\\.[0-9]+(-(alpha|beta|rc)[.0-9]*)?)([-_.].*)?$/\\2/p')"
	if [ -n "$_v" ]; then
		echo "GITHUB/download/v$_v/$_file"
	else
		echo "GITHUB/latest/download/$_file"
	fi
}
""".replace("MIRROR", MIRROR).replace("GITHUB", GITHUB)

PS1_OLD = """function Get-File([string]$url, [string]$path) {
	Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $path
}
"""

PS1_NEW = """# Get-File downloads a file. A file of Paddock's download mirror
# (dl.paddock.ing) that the mirror does not give is downloaded from the
# GitHub release it copies.
function Get-File([string]$url, [string]$path) {
	try {
		Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $path
	} catch {
		$alt = Get-GitHubUrl $url
		if (-not $alt) { throw }
		Write-Host "dl.paddock.ing failed: downloading from GitHub, $alt"
		Invoke-WebRequest -UseBasicParsing -Uri $alt -OutFile $path
	}
}

# Get-GitHubUrl returns the address on GitHub of the mirror's file: /f/<name>
# is the file of the release of the version in its name (a delta's is the
# version it goes to), else of the latest release; $null for another address.
function Get-GitHubUrl([string]$url) {
	$mirror = 'MIRROR'
	if (-not $url.StartsWith($mirror)) { return $null }
	$file = $url.Substring($mirror.Length)
	$name = [uri]::UnescapeDataString($file)
	$v = $null
	if ($name -match '-to-(\\d+\\.\\d+\\.\\d+(-(alpha|beta|rc)[.0-9]*)?)-') {
		$v = $Matches[1]
	} elseif ($name -match '^([^0-9]*[-_])?(\\d+\\.\\d+\\.\\d+(-(alpha|beta|rc)[.0-9]*)?)([-_.].*)?$') {
		$v = $Matches[2]
	}
	if ($v) { return 'GITHUB/download/v' + $v + '/' + $file }
	return 'GITHUB/latest/download/' + $file
}
""".replace("MIRROR", MIRROR).replace("GITHUB", GITHUB)


def patch(path):
    with open(path, encoding="utf-8") as f:
        text = f.read()
    if MARK in text:
        return "already falls back"
    old, new = (PS1_OLD, PS1_NEW) if path.endswith(".ps1") else (SH_OLD, SH_NEW)
    if text.count(old) != 1:
        sys.exit(f"install-fallback: {path} does not download as mygo's scripts did: update deploy/dl/install-fallback.py")
    if MIRROR not in text:
        sys.exit(f"install-fallback: {path} does not download from {MIRROR} (updates.url in app/mygo.json)")
    text = text.replace(old, new)
    with open(path, "w", encoding="utf-8", newline="") as f:
        f.write(text)
    return "falls back to GitHub"


def main(paths):
    if not paths:
        sys.exit("usage: install-fallback.py install.sh|install.ps1 ...")
    for p in paths:
        print(f"{p}: {patch(p)}")


if __name__ == "__main__":
    main(sys.argv[1:])
