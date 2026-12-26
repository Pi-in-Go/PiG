#!/bin/sh
# SPDX-License-Identifier: MIT
#
# PiG Roam installer for macOS, Linux and Android (Termux).
#
#   curl -fsSL https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.sh | sh
#
# Downloads the PiG Roam release for this machine from GitHub Releases, checks it against the release's SHA256SUMS, and
# installs it for this user, without sudo. It stops before it changes anything when there is no release, no checksum, or a
# checksum that differs. `pig-roam update` runs it too, with PIG_ROAM_UPDATE=1: that replaces the copy it runs from and adds
# nothing beside it.
#
#   macOS    PiG Roam.app in /Applications, or ~/Applications when that is not writable, and the pig-roam command
#   Linux    the pig-roam command, which also opens the desktop window, and an entry in the desktop's menu
#   Android  the pig-roam command, a server to open in the phone's browser
#
# Then `pig-roam setup` fetches Node.js and the pig agent, each only when this machine has none.
#
# Environment:
#   PIG_ROAM_VERSION        install this version (for example 0.2.0) instead of the newest
#   PIG_ROAM_INSTALL_DIR    where the pig-roam command goes (default: ~/.local/bin, or $PREFIX/bin in Termux)
#   PIG_ROAM_APP_DIR        where PiG Roam.app goes on macOS
#   PIG_ROAM_NO_SETUP       set to 1 to skip `pig-roam setup`
#   PIG_ROAM_RELEASES_URL   the list of releases (default: GitHub's API)
#   PIG_ROAM_DOWNLOAD_BASE  release download root (default: https://github.com/Pi-in-Go/PiG/releases/download)
#
# The whole script is one function called on its last line, so a truncated download runs nothing.

set -eu

main() {
  releases_url=${PIG_ROAM_RELEASES_URL:-https://api.github.com/repos/Pi-in-Go/PiG/releases?per_page=100}
  download_base=${PIG_ROAM_DOWNLOAD_BASE:-https://github.com/Pi-in-Go/PiG/releases/download}

  need uname
  need tar
  need mktemp
  if command -v curl >/dev/null 2>&1; then downloader=curl; else downloader=wget; fi
  need "$downloader"
  platform=$(detect_platform)
  os=${platform%-*}
  if [ "$os" = android ] && [ -n "${PREFIX:-}" ]; then bin_dir=$PREFIX/bin; else bin_dir=${HOME:?HOME is not set}/.local/bin; fi
  bin_dir=${PIG_ROAM_INSTALL_DIR:-$bin_dir}

  work=$(mktemp -d 2>/dev/null || mktemp -d -t pig-roam-install)
  staged=
  app=
  fresh=
  old=
  trap clean_up EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  update=${PIG_ROAM_UPDATE:-}
  # The pig-roam command of a Mac runs the program in the app, wherever that command is: only the app is replaced.
  if [ "$update" = 1 ] && [ "$os" = darwin ]; then bin_dir=$work; fi

  version=${PIG_ROAM_VERSION:-}
  if [ -z "$version" ]; then
    fetch "$releases_url" "$work/releases" || fail "could not read the list of releases at ${releases_url}"
    version=$(newest_version "$work/releases")
    [ -n "$version" ] || fail "no PiG Roam release is published yet"
  fi
  version=${version#v}
  valid_version "$version" || fail "not a release version: $version"

  name="pig-roam-${version}-${platform}"
  archive="${name}.tar.gz"
  release_url="${download_base%/}/apps/pig-roam/v${version}"
  say "Downloading PiG Roam ${version} for ${platform}"
  fetch "${release_url}/SHA256SUMS" "$work/SHA256SUMS" ||
    fail "PiG Roam ${version} has no SHA256SUMS at ${release_url}; refusing to install what cannot be checked"
  fetch "${release_url}/${archive}" "$work/$archive" || fail "could not download ${release_url}/${archive}"
  expected=$(expected_sha256 "$work/SHA256SUMS" "$archive")
  [ -n "$expected" ] || fail "SHA256SUMS has no single valid entry for ${archive}"
  actual=$(sha256_of "$work/$archive")
  [ "$actual" = "$expected" ] || fail "checksum mismatch for ${archive}: expected ${expected}, got ${actual}"
  say "Verified SHA-256 ${actual}"
  mkdir "$work/extract"
  tar -xzf "$work/$archive" -C "$work/extract"

  mkdir -p "$bin_dir"
  staged="$bin_dir/.pig-roam.install.$$"
  case "$os" in
    darwin) install_app ;;
    linux) stage_program pig-roam ;;
    android) stage_program pig-roam-cli ;;
  esac
  "$staged" --version >/dev/null 2>&1 || fail "the downloaded PiG Roam does not run on this machine"
  mv -f "$staged" "$bin_dir/pig-roam"
  staged=
  if [ "$os" = linux ]; then add_to_menu; fi
  if [ "$update" = 1 ]; then
    say "Updated to PiG Roam ${version}"
    return 0
  fi
  say "Installed $("$bin_dir/pig-roam" --version) to ${bin_dir}/pig-roam"

  if [ "${PIG_ROAM_NO_SETUP:-}" != 1 ]; then
    "$bin_dir/pig-roam" setup || say "PiG Roam is installed, but its setup did not finish. Run \`pig-roam setup\` to try again"
  fi
  case ":${PATH:-}:" in
    *":${bin_dir}:"*) ;;
    *) say "Add ${bin_dir} to PATH to run pig-roam, for example: export PATH=\"${bin_dir}:\$PATH\"" ;;
  esac
  case "$os" in
    darwin) say "Open PiG Roam from ${app_dir}, or run: pig-roam" ;;
    linux) say "Run pig-roam for the window, or pig-roam start for a server to open in a browser" ;;
    android) say "Run pig-roam start, then open the link it prints" ;;
  esac
}

# stage_program NAME puts the archive's program beside its destination: a noexec /tmp cannot run it to check it.
stage_program() {
  from="$work/extract/$name/$1"
  if [ ! -f "$from" ] || [ -L "$from" ]; then fail "${archive} does not contain $1"; fi
  cp "$from" "$staged"
  chmod 0755 "$staged"
}

# install_app replaces PiG Roam.app and stages a pig-roam command that runs the program inside it, so there is one copy to
# keep current. The old app stays until the new one is in place.
install_app() {
  from="$work/extract/$name/PiG Roam.app"
  if [ ! -d "$from" ] || [ -L "$from" ]; then fail "${archive} does not contain PiG Roam.app"; fi
  "$from/Contents/MacOS/PiG Roam" --version >/dev/null 2>&1 || fail "the downloaded PiG Roam does not run on this machine"
  app_dir=${PIG_ROAM_APP_DIR:-/Applications}
  if [ -z "${PIG_ROAM_APP_DIR:-}" ] && { [ ! -w "$app_dir" ] || { [ -e "$app_dir/PiG Roam.app" ] && [ ! -w "$app_dir/PiG Roam.app" ]; }; }; then
    app_dir=$HOME/Applications
  fi
  mkdir -p "$app_dir"
  app="$app_dir/PiG Roam.app"
  fresh="$app_dir/.PiG Roam.app.install.$$"
  old="$app_dir/.PiG Roam.app.old.$$"
  cp -R "$from" "$fresh" || fail "could not write to ${app_dir}"
  if [ -e "$app" ]; then mv "$app" "$old"; fi
  mv "$fresh" "$app" || fail "could not put PiG Roam.app in ${app_dir}"
  rm -rf "$old"
  quoted=$(printf '%s' "$app/Contents/MacOS/PiG Roam" | sed "s/'/'\\\\''/g")
  printf '#!/bin/sh\nexec '\''%s'\'' "$@"\n' "$quoted" >"$staged"
  chmod 0755 "$staged"
}

# add_to_menu installs the desktop entry and its icon. The entry names the program in full: a desktop may not have
# ~/.local/bin on its PATH.
add_to_menu() {
  data=${XDG_DATA_HOME:-$HOME/.local/share}
  entry="$work/extract/$name/pig-roam.desktop"
  icon="$work/extract/$name/pig-roam.png"
  if [ ! -f "$entry" ] || [ ! -f "$icon" ]; then return 0; fi
  if [ "$update" = 1 ] && [ ! -f "$data/applications/pig-roam.desktop" ]; then return 0; fi
  mkdir -p "$data/applications" "$data/icons/hicolor/512x512/apps"
  cp "$icon" "$data/icons/hicolor/512x512/apps/pig-roam.png"
  PIG_ROAM_DESKTOP_EXEC="$bin_dir/pig-roam" awk '
    function desktop_quote(s,    i, c, out) {
      out = "\""
      for (i = 1; i <= length(s); i++) {
        c = substr(s, i, 1)
        if (c == "\\" || c == "\"" || c == "$" || c == "`") out = out "\\" c
        else if (c == "%") out = out "%%"
        else out = out c
      }
      return out "\""
    }
    /^Exec=/ {
      rest = $0
      sub(/^Exec=("([^"\\]|\\.)*"|[^ ]*)/, "", rest)
      print "Exec=" desktop_quote(ENVIRON["PIG_ROAM_DESKTOP_EXEC"]) rest
      next
    }
    /^TryExec=/ { next }
    { print }
  ' "$entry" >"$data/applications/pig-roam.desktop"
}

# clean_up removes what an ended installer began, and puts back an app it moved away.
clean_up() {
  rm -rf "$work" ${staged:+"$staged"} ${fresh:+"$fresh"}
  if [ -z "$old" ] || [ ! -e "$old" ]; then return 0; fi
  if [ -e "$app" ]; then rm -rf "$old"; else mv "$old" "$app"; fi
}

say() {
  printf 'pig-roam-install: %s\n' "$*"
}

fail() {
  printf 'pig-roam-install: error: %s\n' "$*" >&2
  exit 1
}

need() {
  command -v "$1" >/dev/null 2>&1 || fail "this installer needs '$1'"
}

# fetch URL FILE: HTTPS only, failing on any HTTP error.
fetch() {
  case "$downloader" in
    curl) curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$2" "$1" ;;
    wget) wget --https-only -q -O "$2" "$1" ;;
  esac
}

# detect_platform prints OS-ARCH as the release archives name them.
detect_platform() {
  case "$(uname -s)" in
    Linux) if [ "$(uname -o 2>/dev/null)" = Android ]; then os=android; else os=linux; fi ;;
    Darwin) os=darwin ;;
    *) fail "unsupported operating system $(uname -s); on Windows, download the setup program from the release page" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) fail "unsupported CPU architecture $(uname -m)" ;;
  esac
  if [ "$os" = android ] && [ "$arch" != arm64 ]; then fail "PiG Roam publishes Android programs for arm64 only"; fi
  # A Rosetta 2 shell on Apple silicon reports x86_64; install the native app.
  if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
    arch=arm64
  fi
  echo "${os}-${arch}"
}

# newest_version LIST prints the newest PiG Roam release by semver, ignoring drafts and nested/body text,
# and returning a pre-release only when no stable release is present.
newest_version() {
  awk '
    function cmp_semver(a, b,    pa, pb, ca, cb, pre_a, pre_b, ia, ib, na, nb, k, n, anum, bnum, d) {
      sub(/\+.*$/, "", a)
      sub(/\+.*$/, "", b)
      ia = index(a, "-")
      if (ia > 0) { pre_a = substr(a, ia + 1); a = substr(a, 1, ia - 1) } else { pre_a = "" }
      ib = index(b, "-")
      if (ib > 0) { pre_b = substr(b, ib + 1); b = substr(b, 1, ib - 1) } else { pre_b = "" }
      split(a, ca, ".")
      split(b, cb, ".")
      for (k = 1; k <= 3; k++) {
        d = (0 + ca[k]) - (0 + cb[k])
        if (d != 0) return (d > 0) ? 1 : -1
      }
      if (pre_a == "" && pre_b == "") return 0
      if (pre_a == "") return 1
      if (pre_b == "") return -1
      na = split(pre_a, pa, ".")
      nb = split(pre_b, pb, ".")
      n = (na < nb) ? na : nb
      for (k = 1; k <= n; k++) {
        anum = (pa[k] ~ /^[0-9]+$/)
        bnum = (pb[k] ~ /^[0-9]+$/)
        if (anum && bnum) {
          d = (0 + pa[k]) - (0 + pb[k])
          if (d != 0) return (d > 0) ? 1 : -1
        } else if (anum != bnum) {
          return anum ? -1 : 1
        } else if (pa[k] != pb[k]) {
          return (pa[k] > pb[k]) ? 1 : -1
        }
      }
      if (na != nb) return (na > nb) ? 1 : -1
      return 0
    }
    function valid_semver(v) {
      return v ~ /^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$/
    }
    { text = text $0 "\n" }
    END {
      n = length(text)
      brace = 0; bracket = 0; tag = ""; draft = 0; last_key = ""; expect_val = 0
      best_stable = ""; best_any = ""
      for (i = 1; i <= n; i++) {
        c = substr(text, i, 1)
        if (c == "\"") {
          s = ""
          i++
          while (i <= n) {
            ch = substr(text, i, 1)
            if (ch == "\\") {
              i++
              if (i <= n) {
                esc = substr(text, i, 1)
                if (esc == "\"" || esc == "\\" || esc == "/") s = s esc
                else s = s "\\" esc
              }
            } else if (ch == "\"") {
              break
            } else {
              s = s ch
            }
            i++
          }
          if (brace == 1 && bracket == 1) {
            j = i + 1
            while (j <= n && substr(text, j, 1) ~ /[ \t\r\n]/) j++
            if (j <= n && substr(text, j, 1) == ":") {
              last_key = s; expect_val = 1
            } else if (expect_val) {
              if (last_key == "tag_name" && substr(s, 1, 15) == "apps/pig-roam/v") {
                tag = substr(s, 16)
              }
              last_key = ""; expect_val = 0
            }
          }
        } else if (c == "{") {
          brace++
          if (brace == 1 && bracket == 1) {
            tag = ""; draft = 0; last_key = ""; expect_val = 0
          } else if (brace == 2 && bracket == 1) {
            last_key = ""; expect_val = 0
          }
        } else if (c == "}") {
          if (brace == 1 && bracket == 1) {
            if (!draft && tag != "" && valid_semver(tag)) {
              if (index(tag, "-") == 0) {
                if (best_stable == "" || cmp_semver(tag, best_stable) > 0) best_stable = tag
              }
              if (best_any == "" || cmp_semver(tag, best_any) > 0) best_any = tag
            }
            tag = ""; draft = 0; last_key = ""; expect_val = 0
          }
          brace--
        } else if (c == "[") {
          bracket++
          if (brace == 1 && bracket == 2) { last_key = ""; expect_val = 0 }
        } else if (c == "]") {
          bracket--
        } else if (c == ",") {
          if (brace == 1 && bracket == 1) { last_key = ""; expect_val = 0 }
        } else if (brace == 1 && bracket == 1 && expect_val && c ~ /[A-Za-z0-9-]/) {
          if (substr(text, i, 4) == "true") {
            if (last_key == "draft") draft = 1
            i += 3
          }
          last_key = ""; expect_val = 0
        }
      }
      if (best_stable != "") print best_stable
      else if (best_any != "") print best_any
    }
  ' "$1"
}

valid_version() {
  printf '%s\n' "$1" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'
}

# expected_sha256 SUMS NAME prints the digest of NAME only when exactly one well-formed line names it.
expected_sha256() {
  awk -v name="$2" '
    ($2 == name || $2 == "*" name) && NF == 2 { count++; digest = tolower($1) }
    END { if (count == 1 && digest ~ /^[0-9a-f]+$/ && length(digest) == 64) print digest }
  ' "$1"
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print tolower($1)}'
  else
    fail "this installer needs sha256sum or shasum to check the download"
  fi
}

main "$@"
