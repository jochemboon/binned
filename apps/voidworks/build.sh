#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
VW="$ROOT/third_party/voidworks"
MUSL_CC="$ROOT/third_party/toolchain/musl/bin/musl-gcc"
OUT_ELF="$ROOT/dist/apps/voidworks.elf"

if [ ! -x "$MUSL_CC" ]; then
    echo "ERROR: musl-gcc not found at $MUSL_CC" >&2
    exit 1
fi
if [ ! -d "$VW" ]; then
    echo "ERROR: Voidworks source copy not found at $VW" >&2
    exit 1
fi

mkdir -p "$(dirname "$OUT_ELF")"

(
    cd "$VW"
    CC_x86_64_unknown_linux_musl="$MUSL_CC" \
    RUSTFLAGS="-C target-feature=+crt-static" \
    cargo build \
        --target x86_64-unknown-linux-musl \
        --release \
        -p voidworks-client \
        --bin Voidworks \
        --features binned
)

cp "$VW/target/x86_64-unknown-linux-musl/release/Voidworks" "$OUT_ELF"
chmod +x "$OUT_ELF"
ls -lh "$OUT_ELF"
file "$OUT_ELF"
