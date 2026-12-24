#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Called with the staging directory as cwd. Only the app belongs in the DMG.
set -euo pipefail

sign=${1:?expected true or false}
app="PiG Roam.app"
dmg=PiGRoam.dmg
[[ ! -L $app && ! -L $dmg ]]
if [[ $sign == false && ! -d $app ]]; then exit 0; fi

work=$(mktemp -d "${RUNNER_TEMP:?}/apple-sign.XXXXXXXX")
keychain="$work/signing.keychain-db"
cleanup() {
	local status=$?
	if [[ -f $keychain ]]; then
		security delete-keychain "$keychain" || status=1
	fi
	rm -rf "$work" || status=1
	exit "$status"
}
trap cleanup EXIT

import_identity() {
	local password
	umask 077
	password=$(openssl rand -hex 32)
	printf '%s' "$APPLE_DEVELOPER_CERT_P12_B64" | base64 -D > "$work/cert.p12"
	printf '%s' "$APPLE_API_KEY_P8_B64" | base64 -D > "$work/key.p8"
	security create-keychain -p "$password" "$keychain"
	security set-keychain-settings -lut 21600 "$keychain"
	security unlock-keychain -p "$password" "$keychain"
	security import "$work/cert.p12" -k "$keychain" -P "$APPLE_DEVELOPER_CERT_PASSWORD" -T /usr/bin/codesign
	security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" >/dev/null
	identity=$(security find-identity -v -p codesigning "$keychain" | awk '/"Developer ID Application: / { print $2 }')
	[[ $identity =~ ^[[:xdigit:]]{40}$ ]] || { echo 'Expected one valid Developer ID Application identity' >&2; exit 1; }
	umask 022
}

sign_file() {
	codesign --force --timestamp --keychain "$keychain" --sign "$identity" "$@"
}

notarize() {
	xcrun notarytool submit "$1" --wait --output-format json --key "$work/key.p8" \
		--key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID" > "$work/result.json"
	cat "$work/result.json"
	[[ $(plutil -extract status raw -o - "$work/result.json") == Accepted ]] || {
		echo 'Notarization was not accepted' >&2
		exit 1
	}
}

staple() {
	xcrun stapler staple "$1"
	xcrun stapler validate "$1"
	codesign --verify --strict --deep "$1"
}

if [[ $sign == true ]]; then
	shopt -s nullglob dotglob
	targets=()
	for file in ./*; do
		if [[ -f $file && -x $file ]]; then
			[[ ! -L $file ]]
			targets+=("$file")
		fi
	done
	if [[ -d $app ]]; then targets+=("$app"); fi
	(( ${#targets[@]} )) || { echo 'No staged executables' >&2; exit 1; }
	import_identity
	for target in "${targets[@]}"; do
		sign_file --options runtime "$target"
		codesign --verify --strict --deep "$target"
	done
	# Raw executables cannot be stapled. Submit their signed bytes alongside
	# the app in a ZIP so Gatekeeper can fetch their tickets from Apple.
	zip -qry "$work/signed.zip" "${targets[@]}"
	notarize "$work/signed.zip"
	if [[ -d $app ]]; then staple "$app"; fi
fi

if [[ -d $app ]]; then
	mkdir "$work/image"
	ditto "$app" "$work/image/$app"
	ln -s /Applications "$work/image/Applications"
	hdiutil create -volname "PiG Roam" -srcfolder "$work/image" -fs HFS+ -format UDZO "$dmg"
	if [[ $sign == true ]]; then
		sign_file "$dmg"
		codesign --verify --strict "$dmg"
		notarize "$dmg"
		staple "$dmg"
	fi
fi
