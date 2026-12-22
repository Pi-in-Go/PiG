# syntax=docker/dockerfile:1.7
# SPDX-License-Identifier: MIT

# Pre-baked Linux CI container image for PiG verification jobs.
# Bakes Ubuntu 24.04 + native apt packages + pinned Go, Node, npm, Rust
# (rustfmt, clippy, wasm32-unknown-unknown, wasm32-wasip1), TinyGo, zstd,
# SBCL, gremlins, and the pre-unpacked pinned Pi oracle under /opt/pig-ci.
#
# All toolchain versions are read from the repository's authoritative pin
# files (.go-version, .node-version, .upstream/pin, automation/dev/toolchains.lock,
# automation/ci/npm-toolchain/package.json, .github/workflows/ci.yml) so a
# single content hash (automation/ci/ci-image-inputs.sh ci) tracks every input.

ARG UBUNTU_BASE=ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391
ARG GREMLINS_VERSION=0.7.0
ARG GREMLINS_SHA256=fea655ddc0719109637698dae8bdca4b7d286e6d3975d7db8666fac2a2664686

FROM ${UBUNTU_BASE}

SHELL ["/bin/bash", "-euo", "pipefail", "-c"]

ARG GREMLINS_VERSION
ARG GREMLINS_SHA256

ENV DEBIAN_FRONTEND=noninteractive \
    PIG_CI_PREBAKED=1 \
    PIG_CI_ROOT=/opt/pig-ci \
    GOROOT=/opt/pig-ci/go \
    RUSTUP_HOME=/opt/pig-ci/rustup \
    CARGO_HOME=/opt/pig-ci/cargo \
    PIG_ZSTD=/opt/pig-ci/zstd/bin/zstd \
    PIG_REQUIRE_ZSTD=1 \
    PIG_SBCL=/opt/pig-ci/sbcl/bin/sbcl \
    SBCL_HOME=/opt/pig-ci/sbcl/lib/sbcl \
    TINYGO=/opt/pig-ci/tinygo/bin/tinygo \
    PIG_PI_BUILD_STORE=/opt/pig-ci/pi-builds \
    PIG_CI_ORACLE_ROOT=/opt/pig-ci/upstream \
    PIG_LIBXCB_PREFIX=/opt/pig-ci/libxcb \
    PKG_CONFIG_PATH=/opt/pig-ci/libxcb/lib/pkgconfig \
    LD_LIBRARY_PATH=/opt/pig-ci/libxcb/lib \
    PATH="/opt/pig-ci/npm-toolchain/node_modules/.bin:/opt/pig-ci/node/bin:/opt/pig-ci/go/bin:/opt/pig-ci/cargo/bin:/opt/pig-ci/sbcl/bin:/opt/pig-ci/tinygo/bin:/opt/pig-ci/zstd/bin:/opt/pig-ci/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

# Stage build inputs in /tmp/pig-ci-src and delete them before the image finishes.
COPY .go-version .node-version /tmp/pig-ci-src/
COPY .upstream/pin /tmp/pig-ci-src/.upstream/pin
COPY .github/workflows/ci.yml /tmp/pig-ci-src/.github/workflows/ci.yml
COPY automation/dev/toolchains.lock /tmp/pig-ci-src/automation/dev/toolchains.lock
COPY automation/ci/install-apt-packages.sh \
     automation/ci/install-native-test-packages.sh \
     automation/ci/build-libxcb.sh \
     automation/ci/install-npm-toolchain.sh \
     automation/ci/install-zstd.sh \
     automation/ci/install-sbcl.sh \
     automation/ci/fetch-pinned.sh \
     automation/ci/npm-locked.py \
     /tmp/pig-ci-src/automation/ci/
COPY automation/ci/npm-toolchain/package.json \
     automation/ci/npm-toolchain/package-lock.json \
     /tmp/pig-ci-src/automation/ci/npm-toolchain/
COPY durable/core/budget/tinygo-install.sh /tmp/pig-ci-src/durable/core/budget/tinygo-install.sh
COPY automation/pin /tmp/pig-ci-src/automation/pin
COPY automation/gen/mirror-upstream.sh \
     automation/gen/pi-post-release-backports.mjs \
     /tmp/pig-ci-src/automation/gen/
COPY automation/gen/catalog-source /tmp/pig-ci-src/automation/gen/catalog-source
COPY extensions/sdk-ts/package.json \
     extensions/sdk-ts/package-lock.json \
     /tmp/pig-ci-src/extensions/sdk-ts/
COPY test/parity/testdata/catalog-generation/replay.mjs \
     /tmp/pig-ci-src/test/parity/testdata/catalog-generation/replay.mjs

# 1. Base utilities + native test apt packages via the repo's shared installer.
RUN apt-get update; \
    apt-get install -y --no-install-recommends \
      bzip2 ca-certificates curl git gzip jq python-is-python3 python3-pip python3-venv \
      sudo tar unzip xz-utils; \
    groupadd -g 1001 pigci; \
    useradd -u 1001 -g 1001 -m -s /bin/bash pigci; \
    echo "pigci ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/pigci; \
    chmod 0440 /etc/sudoers.d/pigci; \
    git config --system --add safe.directory '*'; \
    PIG_CI_PREBAKED=0 SUDO="" PIG_LIBXCB_PREFIX=/opt/pig-ci/libxcb /tmp/pig-ci-src/automation/ci/install-native-test-packages.sh; \
    pkg-config --atleast-version=1.16 xcb; \
    mkdir -p /opt/pig-ci/bin /opt/pig-ci/upstream /opt/pig-ci/pi-builds; \
    rm -rf /var/lib/apt/lists/*

# 2. Go (from .go-version + automation/dev/toolchains.lock checksum).
RUN go_ver="$(tr -d '\r\n' < /tmp/pig-ci-src/.go-version)"; \
    row="$(awk -F'\t' -v v="$go_ver" '!/^#/ && $1=="go" && $2==v && $3=="linux" && $4=="amd64" {print; exit}' /tmp/pig-ci-src/automation/dev/toolchains.lock)"; \
    test -n "$row"; \
    go_url="$(cut -f6 <<<"$row")"; \
    go_sha="$(cut -f7 <<<"$row")"; \
    /tmp/pig-ci-src/automation/ci/fetch-pinned.sh "$go_sha" /tmp/go.tar.gz "$go_url"; \
    tar -C /opt/pig-ci -xzf /tmp/go.tar.gz; \
    rm -f /tmp/go.tar.gz; \
    test "$(/opt/pig-ci/go/bin/go env GOVERSION)" = "go${go_ver}"

# 3. Node (from .node-version, verified against official SHASUMS256.txt) + pinned npm toolchain.
RUN node_ver="$(tr -d '\r\n' < /tmp/pig-ci-src/.node-version)"; \
    tarball="node-v${node_ver}-linux-x64.tar.xz"; \
    curl -fsSL --retry 3 -o /tmp/node-shasums.txt "https://nodejs.org/dist/v${node_ver}/SHASUMS256.txt"; \
    node_sha="$(awk -v f="$tarball" '$2 == f { print $1; exit }' /tmp/node-shasums.txt)"; \
    test -n "$node_sha"; \
    curl -fsSL --retry 3 -o "/tmp/${tarball}" "https://nodejs.org/dist/v${node_ver}/${tarball}"; \
    printf '%s  %s\n' "$node_sha" "/tmp/${tarball}" | sha256sum -c -; \
    mkdir -p /opt/pig-ci/node; \
    tar -C /opt/pig-ci/node --strip-components=1 -xJf "/tmp/${tarball}"; \
    rm -f /tmp/node-shasums.txt "/tmp/${tarball}"; \
    test "$(/opt/pig-ci/node/bin/node --version)" = "v${node_ver}"; \
    cp -r /tmp/pig-ci-src/automation/ci/npm-toolchain /opt/pig-ci/npm-toolchain; \
    cp /tmp/pig-ci-src/automation/ci/install-npm-toolchain.sh /opt/pig-ci/install-npm-toolchain.sh; \
    PIG_CI_PREBAKED=0 bash /opt/pig-ci/install-npm-toolchain.sh; \
    rm -f /opt/pig-ci/install-npm-toolchain.sh; \
    npm_ver="$(awk '$1 == "NPM_VERSION:" { print $2; exit }' /tmp/pig-ci-src/.github/workflows/ci.yml)"; \
    test "$(npm --version)" = "$npm_ver"

# 4. Rust (exact RUST_VERSION from ci.yml + rustfmt, clippy, wasm32 targets).
RUN rust_ver="$(awk '$1 == "RUST_VERSION:" { print $2; exit }' /tmp/pig-ci-src/.github/workflows/ci.yml)"; \
    test -n "$rust_ver"; \
    curl -fsSL --retry 3 https://sh.rustup.rs -o /tmp/rustup-init.sh; \
    sh /tmp/rustup-init.sh -y --no-modify-path --profile minimal --default-toolchain "$rust_ver"; \
    rm -f /tmp/rustup-init.sh; \
    rustup component add rustfmt clippy --toolchain "$rust_ver"; \
    rustup target add wasm32-unknown-unknown wasm32-wasip1 --toolchain "$rust_ver"; \
    test "$(rustc --version | cut -d' ' -f2)" = "$rust_ver"

# 5. TinyGo, zstd, SBCL (all checksum-verified via automation/dev/toolchains.lock), and gremlins.
RUN tinygo_bin="$(PIG_CI_PREBAKED=0 DCORE_TINYGO_CACHE=/tmp/tinygo-cache sh /tmp/pig-ci-src/durable/core/budget/tinygo-install.sh)"; \
    tinygo_root="$(dirname "$(dirname "$tinygo_bin")")"; \
    mv "$tinygo_root" /opt/pig-ci/tinygo; \
    rm -rf /tmp/tinygo-cache; \
    /opt/pig-ci/tinygo/bin/tinygo version; \
    PIG_CI_PREBAKED=0 /tmp/pig-ci-src/automation/ci/install-zstd.sh /opt/pig-ci/zstd; \
    ln -sf "$PIG_ZSTD" /usr/local/bin/zstd; \
    for alias in unzstd zstdcat; do \
      ln -sf "$PIG_ZSTD" "/opt/pig-ci/zstd/bin/$alias"; \
      ln -sf "$PIG_ZSTD" "/usr/local/bin/$alias"; \
    done; \
    /opt/pig-ci/zstd/bin/zstd --version; \
    PIG_CI_PREBAKED=0 /tmp/pig-ci-src/automation/ci/install-sbcl.sh /opt/pig-ci/sbcl; \
    /opt/pig-ci/sbcl/bin/sbcl --version; \
    gremlins_url="https://github.com/go-gremlins/gremlins/releases/download/v${GREMLINS_VERSION}/gremlins_${GREMLINS_VERSION}_linux_amd64.tar.gz"; \
    /tmp/pig-ci-src/automation/ci/fetch-pinned.sh "$GREMLINS_SHA256" /tmp/gremlins.tar.gz "$gremlins_url"; \
    mkdir -p /tmp/gremlins-extract; \
    tar -xzf /tmp/gremlins.tar.gz -C /tmp/gremlins-extract; \
    install -m 0755 /tmp/gremlins-extract/gremlins /opt/pig-ci/bin/gremlins; \
    rm -rf /tmp/gremlins.tar.gz /tmp/gremlins-extract; \
    /opt/pig-ci/bin/gremlins --version

# 6. Pre-unpacked pinned Pi oracle + source mirror under /opt/pig-ci.
RUN cd /tmp/pig-ci-src; \
    export XDG_CACHE_HOME=/opt/pig-ci/cache; \
    python3 automation/pin/pin.py install-oracle; \
    python3 automation/pin/pin.py check-oracle; \
    PIG_CI_PREBAKED=0 bash automation/gen/mirror-upstream.sh; \
    cp -a .upstream/. /opt/pig-ci/upstream/; \
    test -d /opt/pig-ci/upstream/current/packages/coding-agent; \
    rm -rf /root/.npm /opt/pig-ci/cache/checkouts /tmp/pig-ci-src; \
    chmod -R a+rX /opt/pig-ci

# Record baked marker metadata for runtime detection.
RUN { \
      echo "PIG_CI_PREBAKED=1"; \
      echo "GO_VERSION=$(go env GOVERSION)"; \
      echo "NODE_VERSION=$(node --version)"; \
      echo "NPM_VERSION=$(npm --version)"; \
      echo "RUST_VERSION=$(rustc --version | cut -d' ' -f2)"; \
      echo "TINYGO_VERSION=$(tinygo version)"; \
      echo "ZSTD_VERSION=$(zstd --version)"; \
      echo "SBCL_VERSION=$(sbcl --version)"; \
      echo "GREMLINS_VERSION=$(gremlins --version)"; \
    } > /opt/pig-ci/manifest.env; \
    chown -R pigci:pigci /opt/pig-ci; \
    chmod -R a+rX /opt/pig-ci

USER pigci

CMD ["bash"]
