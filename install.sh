#!/bin/sh
# Installs prowlarr-stack: downloads a release, verifies it, unpacks it into
# ~/prowlarr-stack and starts its setup, which asks the questions.
#
#   curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh
set -eu

usage() {
  cat <<'HELP'
Usage: sh install.sh [options]
   or: curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh -s -- [options]

  --dir FOLDER      install here instead of ~/prowlarr-stack
  --version vX.Y.Z  install this release instead of the newest
  --answers FILE    ask nothing: use the answers in FILE (see .env.example)
  --restore FILE    ask nothing: install from a backup made by ./backup
HELP
}

die() { printf 'error: %s\n' "$1" >&2; exit 1; }

readable() {
  { [ -f "$1" ] && [ -r "$1" ]; } || die "there is no file at $1 that this account can read"
  readlink -f "$1"
}

# Everything runs from here, so that a download that breaks off halfway runs
# nothing.
main() {
  releases="https://github.com/media-centaur/prowlarr-stack/releases"
  dir="$HOME/prowlarr-stack" version="" answers="" backup=""
  while [ $# -gt 0 ]; do
    case "$1" in
      -h | --help) usage; exit 0 ;;
      --dir | --version | --answers | --restore) [ $# -ge 2 ] || die "$1 needs a value" ;;
      *) usage >&2; die "unknown option $1" ;;
    esac
    case "$1" in
      --dir) dir="$2" ;;
      --version) version="$2" ;;
      --answers) answers=$(readable "$2") ;;
      --restore) backup=$(readable "$2") ;;
    esac
    shift 2
  done
  case "$dir" in /*) ;; *) dir="$(pwd)/$dir" ;; esac
  [ -z "$answers" ] || [ -z "$backup" ] || die "use --answers or --restore, not both"

  if [ "$(id -u)" = 0 ] && [ -n "${SUDO_USER:-}" ]; then
    die "run this without sudo: the stack belongs to your own account"
  fi
  [ "$(uname -s)" = Linux ] || die "the stack runs on Linux only"
  case "$(uname -m)" in
    x86_64 | amd64 | aarch64 | arm64) ;;
    *) die "there is no version for this processor ($(uname -m))" ;;
  esac
  for tool in curl tar sha256sum; do
    command -v "$tool" >/dev/null 2>&1 || die "$tool is missing. Install it with your system's package manager"
  done

  if [ -e "$dir" ]; then
    [ -x "$dir/setup" ] || die "$dir already exists and holds something else. Choose another folder with --dir"
    [ -z "$answers$backup" ] || die "the stack is already installed in $dir"
    [ -x "$dir/scripts/run" ] || die "an older version is installed in $dir. Update it with: $dir/update"
    begin "$dir"
  fi

  printf '\nDownloading prowlarr-stack\n'
  if [ -z "$version" ]; then
    latest=$(curl -fsSLI --retry 3 --max-time 30 -o /dev/null -w '%{url_effective}' "$releases/latest") ||
      die "github.com can't be reached. Check your internet connection and try again"
    version="${latest##*/}"
  fi
  name="prowlarr-stack-$version"
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  trap 'exit 130' INT TERM
  for file in "$name.tar.gz" SHA256SUMS; do
    curl -fsSL --retry 3 --connect-timeout 30 --max-time 1800 -o "$work/$file" "$releases/download/$version/$file" ||
      die "$file of $version can't be downloaded. Check your internet connection and try again"
  done
  (cd "$work" && sha256sum -c SHA256SUMS >/dev/null 2>&1) || die "the download is damaged. Try again"
  tar tzf "$work/$name.tar.gz" | awk -v p="$name/" 'index($0, p) != 1 || /\.\./ { bad = 1 } END { exit bad }' ||
    die "the download contains files it shouldn't, so nothing was installed"
  tar xzf "$work/$name.tar.gz" -C "$work"
  [ -x "$work/$name/scripts/run" ] ||
    die "$version is older than this installer. If a new release came out just now, try again in a few minutes"
  mkdir -p "$(dirname "$dir")"
  mv "$work/$name" "$dir"
  rm -rf "$work"

  cd "$dir"
  if [ -n "$backup" ]; then
    exec ./restore "$backup" --yes
  elif [ -n "$answers" ]; then
    (umask 077 && cp "$answers" .env && chmod 600 .env)
    exec ./setup --non-interactive
  fi
  begin "$dir"
}

# begin <folder> — starts the conversation. Piped into sh, this script's own
# input is the pipe, so the questions need the terminal itself.
begin() {
  cd "$1"
  if [ ! -t 0 ] && (: < /dev/tty) 2>/dev/null; then exec ./setup < /dev/tty; fi
  exec ./setup
}

main "$@"
