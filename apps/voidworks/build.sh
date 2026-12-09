#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TARGET_ARCH="${TARGET_ARCH:-x86_64}"
case "$TARGET_ARCH" in
    amd64|x86_64)
        TARGET_ARCH="x86_64"
        RUST_TARGET="x86_64-unknown-linux-musl"
        CC_ENV="CC_x86_64_unknown_linux_musl"
        ;;
    arm64|aarch64)
        TARGET_ARCH="aarch64"
        RUST_TARGET="aarch64-unknown-linux-musl"
        CC_ENV="CC_aarch64_unknown_linux_musl"
        ;;
    riscv64)
        TARGET_ARCH="riscv64"
        RUST_TARGET="riscv64gc-unknown-linux-musl"
        CC_ENV="CC_riscv64gc_unknown_linux_musl"
        ;;
    *)
        echo "ERROR: unsupported TARGET_ARCH=$TARGET_ARCH" >&2
        exit 1
        ;;
esac

VW="$ROOT/third_party/voidworks"
MUSL_CC="${MUSL_CC:-$ROOT/third_party/toolchain/musl/bin/musl-gcc}"
if [ -n "${OUT_ELF:-}" ]; then
    OUT_ELF="$OUT_ELF"
elif [ "$TARGET_ARCH" = "x86_64" ]; then
    OUT_ELF="$ROOT/dist/apps/voidworks.elf"
else
    OUT_ELF="$ROOT/dist/apps/linux/$TARGET_ARCH/voidworks.elf"
fi

if [ ! -x "$MUSL_CC" ]; then
    echo "ERROR: musl-gcc not found at $MUSL_CC (set MUSL_CC for cross-compilation)" >&2
    exit 1
fi
if [ ! -d "$VW" ]; then
    echo "ERROR: Voidworks source copy not found at $VW" >&2
    exit 1
fi

mkdir -p "$(dirname "$OUT_ELF")"

(
    cd "$VW"
    env "${CC_ENV}=${MUSL_CC}" \
        RUSTFLAGS="-C target-feature=+crt-static" \
        cargo build \
            --target "$RUST_TARGET" \
            --release \
            -p voidworks-client \
            --bin Voidworks \
            --features binned
)

cp "$VW/target/$RUST_TARGET/release/Voidworks" "$OUT_ELF"
chmod +x "$OUT_ELF"
ls -lh "$OUT_ELF"
file "$OUT_ELF"
