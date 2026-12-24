# Releasing PiG Roam

Run **PiG Roam Release Candidate** manually from `main` for a rehearsal. Enter a version without `v` (for example `0.2.0-rc.1`). Leave `draft` off. No schedule, nightly tag, or automatic publication is enabled. Protect changes to workflows, local actions and release scripts with required review.

The source job archives the dispatch commit. Each platform verifies its SHA-256 before unpacking, then stamps the version and full commit into both binaries. The desktop and CLI builds use `CGO_ENABLED=0` on macOS, Windows and Linux (arm64 and amd64). The separate Android arm64 Termux CLI needs the NDK for bionic and PIE; ELF verification is not a device smoke test. It is not an APK.

MyGo packages the desktop app from `cmd/pig-roam-desktop/mygo.json`: its name, icon, version and link scheme (`pig-roam://`) are in the Mac app, in `pig-roam.exe`, and in the `pig-roam.desktop` and `pig-roam.png` of the Linux archives. To add the app to the menu of a Linux desktop, put `pig-roam` on the `PATH`, then:

```sh
install -Dm644 pig-roam.desktop ~/.local/share/applications/pig-roam.desktop
install -Dm644 pig-roam.png ~/.local/share/icons/hicolor/512x512/apps/pig-roam.png
```

## One-time organization setup

1. Create the `signing` environment in PiG. Restrict deployments to approved branches and protected release tags, require independent reviewers, prevent self-review and restrict bypass. Allow only reviewed native builds to run with credentials. Use environment secrets or organization secrets restricted to this repository. A secret set in `release` alone is not visible to the signing jobs. The `candidate` environment needs no secrets.
2. Separately protect `release` for manifest signing and draft creation. Require independent approval, block self-review and administrator bypass, and restrict deployments to `main` for rehearsals. Protect `main` before dispatch. Add an exact reviewed, protected version tag to the allowlist only when authorized to draft. Only the draft job has contents write. Enable Actions OIDC and GitHub artifact attestations. Never approve a rerun of an unreviewed workflow revision with signing credentials.
3. For a dry run, leave **all** credentials of an unconfigured platform unset. Its step prints a skip notice. Partial configuration, failed signing, verification or notarization fails the build. `require_signing: true` requires both native platforms. It does not configure update signing.

### Developer ID and notarization

Export one valid **Developer ID Application** identity including its private key as a password-protected PKCS#12 file. Set `APPLE_DEVELOPER_CERT_P12_B64` to the single-line base64 of that file and `APPLE_DEVELOPER_CERT_PASSWORD` to its password. Create an App Store Connect team API key authorized for notarization. Set `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID` and `APPLE_API_KEY_P8_B64` (single-line base64 of the downloaded `.p8`). Use a secret manager or stdin for uploads; never commit the originals or paste decoded values in logs.

The macOS runner imports the identity into a temporary keychain. It signs both executables and `PiG Roam.app` with hardened runtime and timestamp, submits their ZIP to notarytool, requires `Accepted`, and staples the app. Standalone executables rely on online tickets. It then builds, signs, notarizes and staples the DMG. Check the app with `spctl --assess --type execute -vv "PiG Roam.app"` on a clean Mac before release.

### Microsoft Azure Artifact Signing

Create the signing account and a validated public-trust certificate profile. Give an Entra workload identity **Artifact Signing Certificate Profile Signer** (formerly Trusted Signing Certificate Profile Signer) at the profile scope. Give it enough subscription visibility for Azure CLI login. Create a GitHub federated credential with issuer `https://token.actions.githubusercontent.com`, audience `api://AzureADTokenExchange` and subject `repo:Pi-in-Go/PiG:environment:signing`. Do not create a client password.

Set `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_SUBSCRIPTION_ID`, `AZURE_SIGNING_ENDPOINT` (regional HTTPS URL from the account), `AZURE_SIGNING_ACCOUNT` (account name), and `AZURE_SIGNING_CERT_PROFILE` (profile name). Azure login uses OIDC. `Azure/artifact-signing-action` is the renamed `azure/trusted-signing-action`. The Windows job verifies the signed CLI and desktop executable with `signtool verify /pa` before packaging them, then signs and verifies the installer separately.

### Update metadata

`automation/release/update-trust.pem` pins one Ed25519 public key (SubjectPublicKeyInfo PEM, the same public format as PiG). Distribute this file independently of the packet. Set `PIG_ROAM_UPDATE_SIGNING_KEY` in the `release` environment to the matching PKCS#8 PEM text. Never commit private key material. An unset secret skips manifest signing; a mismatched key fails assembly. The packet always contains `update.json`; when configured it also contains `update.json.sig`, a base64 signature over the exact bytes. With the trusted public file alongside the packet, verify using OpenSSL 3:

```sh
openssl base64 -d -in update.json.sig -out update.sig
openssl pkeyutl -verify -pubin -inkey update-trust.pem -rawin -in update.json -sigfile update.sig
```

## Evidence and human release gate

Download `pig-roam-release-packet`. Run `sha256sum -c SHA256SUMS` and `sha256sum -c EVIDENCE-SHA256SUMS` (on macOS use `shasum -a 256 -c`). Verify each file in the archive list with `gh attestation verify FILE --bundle FILE.sigstore.json --repo Pi-in-Go/PiG`. Review both SBOMs, inventory, unresolved licenses and Grype SARIF for source and every target. High or critical vulnerabilities block assembly. Native runners extract and exercise both binaries, migration help, version, isolated health, Durable and shutdown. Test other architectures and installation on clean devices separately.

For a draft, select the **already existing, reviewed** `apps/pig-roam/v<version>` tag as the dispatch ref, set `require_signing` and `draft`, and approve the environments after inspecting the commit and evidence. The draft job rejects a changed tag, does not create a tag and does not replace an existing release. Inspect the draft and verify the public trust material before any separately authorized manual publication.

**Publish with `gh release edit apps/pig-roam/v<version> -R Pi-in-Go/PiG --draft=false --latest=false`.** PiG and PiG Roam share this repository, and `pig update` and PiG's installer read the release GitHub calls latest. A PiG Roam release marked latest gives them the wrong files, so do not use the web page's *Publish* button with *Set as the latest release* ticked. `install.sh` finds PiG Roam's releases by their tags. So does every installed copy: once published, a stable release is offered to its owner within about six hours, and `pig-roam update` installs it.

An unsigned Mac build works when `install.sh` installs it. macOS warns about a downloaded `.dmg` or archive that is neither signed nor notarized, so publish those for general use only after Developer ID signing.

## Mobile apps

Use Go 1.27.5, Python 3 and the pinned MyGo host. The Swift and Android bridges require native SDKs and cgo; this does not change the desktop or CLI builds. Set `MOBILE_VERSION` (default `0.2.0`) and an increasing integer `MOBILE_BUILD` (default `1`).

- `make ios-sim`: full Xcode, selected with `xcode-select`, with the iOS Simulator SDK. Install the resulting app on a booted simulator with `xcrun simctl install booted "dist/ios-simulator/PiG Roam.app"`.
- `make ios-ipa`: also install an Apple Distribution identity with its private key and an App Store provisioning profile covering `dev.piingo.pigroam`. Set `IOS_PROFILE` to select a profile file. A Developer ID Application identity is not an iOS distribution identity.
- `make android-apk android-aab`: install JDK 17, Android SDK platform 36, build-tools 36.0.0 and NDK 28.2.13676358. Set `JAVA_HOME`, `ANDROID_HOME`, `ANDROID_NDK_HOME`. Supply `ANDROID_KEYSTORE_B64` (base64 of the upload keystore), `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, and `ANDROID_KEY_PASSWORD`. Either target builds both packages and verifies the upload identity. No debug-key fallback. The packages support arm64-v8a and x86_64; PiG v0.9.5 does not compile for 32-bit ARM.

PR checks build the simulator app and run `make android-apk-debug` with Android's disposable debug identity. The APK under `dist/android-debug/` is for verification only. CI checks both ZIP offsets and ELF load alignment for 16 KB pages. Neither check uses a signing environment.

For distribution, allow protected `main` in the reviewer-protected `mobile-signing` environment and set the four Android secrets above and the iOS/App Store Connect secrets (`IOS_DISTRIBUTION_P12_B64`, `IOS_DISTRIBUTION_PASSWORD`, `IOS_PROVISIONING_PROFILE_B64`, `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID`, `APPLE_API_KEY_P8_B64`) there. Register the bundle ID and create the App Store Connect record first. Dispatch **PiG Roam Signed Mobile Distribution** with `version`, `build_number` and `platform`. `android` retains signed artifacts without Play publication; **`testflight` validates and uploads the IPA**.

### Device checks

Use a PiG Roam server with this sign-in page. Run it with `--allow-remote`; enable `--allow-remote-terminal` only when you intend to allow shell access. Forward HTTPS and WebSockets with the original Host header through a trusted LAN or Tailscale gateway. The gateway must reach PiG Roam over a non-loopback interface: loopback peers have local privileges. Restrict direct HTTP access to the gateway.

Connect to the HTTPS server root. Verify the displayed origin, run `pig-roam owner-link` on the host, and paste the full one-time link into the server’s sign-in form. The form redeems the fragment on that HTTPS origin, never navigating to the CLI’s HTTP address. Verify skins, coding and terminal access, then relaunch and reconnect. Only the origin and last mode are stored by the launcher; the WebView keeps the remote session. Sign out remotely before forgetting an address. `pig-roam://home` returns to the launcher; external links cannot select a server or supply credentials.

Embedded mode stores one Durable conversation in app-private SQLite. Select OpenAI or Anthropic, a catalog model and a key for this visit. Requests send conversation history to that provider. The ANSI preview uses the embedded terminal engine, not a local shell. Local harness discovery, Node, shell commands and PTYs are unavailable in this mode on both platforms. Check that the conversation survives relaunch and that credentials do not.
