GOWORK := off
export GOWORK

INSTALL_DIR ?= $(HOME)/.local/bin
DIST_DIR ?= dist
MOBILE_VERSION ?= 0.3.0
MOBILE_BUILD ?= 1
export DIST_DIR MOBILE_VERSION MOBILE_BUILD

TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64

.PHONY: build build-all test test-e2e vet portmap-check branding-check install clean

build:
	mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 go build -trimpath -o $(DIST_DIR)/pig-roam-cli ./cmd/pig-roam
	cd cmd/pig-roam-desktop && CGO_ENABLED=0 go build -trimpath -o ../../$(DIST_DIR)/pig-roam .

build-all:
	mkdir -p $(DIST_DIR)
	@set -eu; \
	for target in $(TARGETS); do \
		goos=$${target%/*}; \
		goarch=$${target#*/}; \
		ext=""; \
		desktop_ldflags=""; \
		if [ "$$goos" = "windows" ]; then ext=".exe"; desktop_ldflags="-H=windowsgui"; fi; \
		echo "Building $$goos/$$goarch..."; \
		CGO_ENABLED=0 GOOS="$$goos" GOARCH="$$goarch" go build -trimpath -o "$(DIST_DIR)/pig-roam-cli-$$goos-$$goarch$$ext" ./cmd/pig-roam; \
		(cd cmd/pig-roam-desktop && CGO_ENABLED=0 GOOS="$$goos" GOARCH="$$goarch" go build -trimpath -ldflags "$$desktop_ldflags" -o "../../$(DIST_DIR)/pig-roam-$$goos-$$goarch$$ext" .); \
	done

# Mobile only: MyGo links with Xcode or the Android NDK via cgo.
.PHONY: ios-sim ios-ipa android-apk android-aab android-packages android-apk-debug
ios-sim ios-ipa android-apk-debug:
	python3 automation/mobile/build.py $@

# MyGo assembles both artifacts in one Gradle invocation.
android-apk android-aab: android-packages
android-packages:
	python3 automation/mobile/build.py android

vet:
	go vet ./...
	cd cmd/pig-roam-desktop && go vet .

.PHONY: route-check interface-check closure-check
route-check:
	go run ./scripts/closure -routes

interface-check:
	go run ./scripts/closure -interfaces $(if $(PI_UPSTREAM),-upstream "$(PI_UPSTREAM)")

closure-check: route-check interface-check

portmap-check: closure-check
	python3 scripts/check-portmap.py

branding-check:
	python3 scripts/check-branding.py

test:
	go test -count=1 -race ./scripts/closure ./internal/fleet ./internal/runtime ./internal/server
	cd cmd/pig-roam-desktop && go test -count=1 -race .

test-e2e: browser-e2e
	node --test internal/server/testdata/terminal-*.test.mjs

.PHONY: browser-e2e
browser-e2e:
	@set -eu; \
	CHROME="$${CHROME_BIN:-}"; \
	if [ -z "$$CHROME" ]; then \
		for p in "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" "$$(command -v google-chrome 2>/dev/null || true)" "$$(command -v chromium 2>/dev/null || true)" "$$(command -v chromium-browser 2>/dev/null || true)"; do \
			if [ -n "$$p" ] && [ -x "$$p" ]; then CHROME="$$p"; break; fi; \
		done; \
	fi; \
	if [ -z "$$CHROME" ] || ! command -v bun >/dev/null 2>&1; then \
		echo "Missing Chrome/Chromium (CHROME_BIN) or bun" >&2; \
		exit 1; \
	fi; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	export CHROME_BIN="$$CHROME" PIG_ROAM_BIN="$$tmp/pig-roam"; \
	go build -p=2 -o "$$PIG_ROAM_BIN" ./cmd/pig-roam; \
	bun internal/server/testdata/move_drag_transcript_e2e.mjs; \
	bun internal/server/testdata/things_views_e2e.mjs; \
	node internal/server/testdata/remote_browser_e2e.mjs; \
	if [ "$$(go env CGO_ENABLED)" != 0 ]; then \
		CGO_ENABLED=0 go build -p=2 -o "$$PIG_ROAM_BIN" ./cmd/pig-roam; \
	fi; \
	bun internal/server/testdata/roamgui_plugins_e2e.mjs; \
	bun internal/server/testdata/titlebar_geometry_e2e.mjs

install:
	mkdir -p $(INSTALL_DIR)
	cd cmd/pig-roam-desktop && CGO_ENABLED=0 go build -trimpath -o $(INSTALL_DIR)/pig-roam.tmp .
	mv -f $(INSTALL_DIR)/pig-roam.tmp $(INSTALL_DIR)/pig-roam

clean:
	rm -rf $(DIST_DIR)
