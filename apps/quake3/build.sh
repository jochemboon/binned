#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TARGET_ARCH="${TARGET_ARCH:-x86_64}"
case "$TARGET_ARCH" in
    amd64|x86_64)  TARGET_ARCH="x86_64" ;;
    arm64|aarch64) TARGET_ARCH="aarch64" ;;
    riscv64)       TARGET_ARCH="riscv64" ;;
    ppc64le)       TARGET_ARCH="ppc64le" ;;
    *)
        echo "ERROR: unsupported TARGET_ARCH=$TARGET_ARCH" >&2
        exit 1
        ;;
esac
IOQ3="$ROOT/third_party/ioq3"
MUSL_CC="${MUSL_CC:-$ROOT/third_party/toolchain/musl/bin/musl-gcc}"
OBJ_DIR="$IOQ3/build-binned-$TARGET_ARCH"
if [ -n "${OUT_ELF:-}" ]; then
    OUT_ELF="$OUT_ELF"
elif [ "$TARGET_ARCH" = "x86_64" ]; then
    OUT_ELF="$ROOT/dist/apps/quake3.elf"
else
    OUT_ELF="$ROOT/dist/apps/linux/$TARGET_ARCH/quake3.elf"
fi
PAK1="$ROOT/apps/quake3/pak1_binq3.pk3"
PAK0="$ROOT/third_party/q3demo/pak0.pk3"

if [ ! -x "$MUSL_CC" ]; then
    echo "ERROR: musl-gcc not found at $MUSL_CC" >&2
    exit 1
fi
if [ ! -f "$PAK0" ]; then
    echo "ERROR: Q3A Demo pak0.pk3 not found at $PAK0" >&2
    exit 1
fi

# 1. Build pak1_binq3.pk3 containing compiled ioquake3 QVMs (cgame, qagame, ui) + autoexec.cfg
python3 - "$IOQ3/build-qvm/Release/baseq3/vm" "$PAK1" <<'PY'
import os, sys, zipfile
vm_dir, out_pk3 = sys.argv[1], sys.argv[2]
autoexec = """// Binned MicroVM default Quake III Arena config
set sv_pure 0
set vm_cgame 2
set vm_game 2
set vm_ui 2
set r_fullscreen 0
set r_overBrightBits 0
set r_mapOverBrightBits 2
set r_ignorehwgamma 1
set r_picmip 0
set r_texturebits 32
set r_colorbits 32
set r_depthbits 24
set r_stencilbits 0
set r_ext_compressed_textures 0
set com_maxfps 125
set cg_autoswitch 0
set cg_drawFPS 1
set sensitivity 3.0
set name "Binned"
set model "sarge"
set headmodel "sarge"
set bot_enable 1
"""
with zipfile.ZipFile(out_pk3, 'w', compression=zipfile.ZIP_DEFLATED) as zf:
    for name in ('cgame.qvm', 'qagame.qvm', 'ui.qvm'):
        zf.write(os.path.join(vm_dir, name), f'vm/{name}')
    zf.writestr('autoexec.cfg', autoexec)
PY

mkdir -p "$OBJ_DIR" "$(dirname "$OUT_ELF")"

CFLAGS=(
    -O2 -pipe -fno-strict-aliasing -std=gnu99 -DNDEBUG
    -DBOTLIB -DSTANDALONE -DNO_GZIP -DUSE_INTERNAL_JPEG
    -DPRODUCT_VERSION=\"1.36-binned\"
    -DPRODUCT_DATE=\"Dec\ 08\ 2026\"
    -DARCH_STRING=\"$TARGET_ARCH\"
    -I"$ROOT/apps/quake3/shims"
    -I"$ROOT/apps/quake3"
    -I"$IOQ3/code/thirdparty/zlib-1.3.1"
    -I"$IOQ3/code/thirdparty/jpeg-9f"
    -I"$IOQ3/code/qcommon"
    -I"$IOQ3/code/client"
    -I"$IOQ3/code/server"
    -I"$IOQ3/code/renderercommon"
    -I"$IOQ3/code/renderergl1"
    -I"$IOQ3/code/sys"
    -Wno-unused-result -Wno-format-truncation -Wno-stringop-overflow -Wno-misleading-indentation
)

SOURCES=(
    # qcommon
    "$IOQ3/code/qcommon/cm_load.c"
    "$IOQ3/code/qcommon/cm_patch.c"
    "$IOQ3/code/qcommon/cm_polylib.c"
    "$IOQ3/code/qcommon/cm_test.c"
    "$IOQ3/code/qcommon/cm_trace.c"
    "$IOQ3/code/qcommon/cmd.c"
    "$IOQ3/code/qcommon/common.c"
    "$IOQ3/code/qcommon/cvar.c"
    "$IOQ3/code/qcommon/files.c"
    "$IOQ3/code/qcommon/md4.c"
    "$IOQ3/code/qcommon/md5.c"
    "$IOQ3/code/qcommon/msg.c"
    "$IOQ3/code/qcommon/net_chan.c"
    "$IOQ3/code/qcommon/net_ip.c"
    "$IOQ3/code/qcommon/huffman.c"
    "$IOQ3/code/qcommon/q_math.c"
    "$IOQ3/code/qcommon/q_shared.c"
    "$IOQ3/code/qcommon/unzip.c"
    "$IOQ3/code/qcommon/ioapi.c"
    "$IOQ3/code/qcommon/vm.c"
    "$IOQ3/code/qcommon/vm_interpreted.c"

    # server
    "$IOQ3/code/server/sv_bot.c"
    "$IOQ3/code/server/sv_client.c"
    "$IOQ3/code/server/sv_ccmds.c"
    "$IOQ3/code/server/sv_game.c"
    "$IOQ3/code/server/sv_init.c"
    "$IOQ3/code/server/sv_main.c"
    "$IOQ3/code/server/sv_net_chan.c"
    "$IOQ3/code/server/sv_snapshot.c"
    "$IOQ3/code/server/sv_world.c"

    # client
    "$IOQ3/code/client/cl_cgame.c"
    "$IOQ3/code/client/cl_cin.c"
    "$IOQ3/code/client/cl_console.c"
    "$IOQ3/code/client/cl_input.c"
    "$IOQ3/code/client/cl_keys.c"
    "$IOQ3/code/client/cl_main.c"
    "$IOQ3/code/client/cl_net_chan.c"
    "$IOQ3/code/client/cl_parse.c"
    "$IOQ3/code/client/cl_scrn.c"
    "$IOQ3/code/client/cl_ui.c"
    "$IOQ3/code/client/cl_avi.c"
    "$IOQ3/code/client/snd_adpcm.c"
    "$IOQ3/code/client/snd_dma.c"
    "$IOQ3/code/client/snd_mem.c"
    "$IOQ3/code/client/snd_mix.c"
    "$IOQ3/code/client/snd_wavelet.c"
    "$IOQ3/code/client/snd_main.c"
    "$IOQ3/code/client/snd_codec.c"
    "$IOQ3/code/client/snd_codec_wav.c"

    # botlib
    "$IOQ3/code/botlib/be_aas_bspq3.c"
    "$IOQ3/code/botlib/be_aas_cluster.c"
    "$IOQ3/code/botlib/be_aas_debug.c"
    "$IOQ3/code/botlib/be_aas_entity.c"
    "$IOQ3/code/botlib/be_aas_file.c"
    "$IOQ3/code/botlib/be_aas_main.c"
    "$IOQ3/code/botlib/be_aas_move.c"
    "$IOQ3/code/botlib/be_aas_optimize.c"
    "$IOQ3/code/botlib/be_aas_reach.c"
    "$IOQ3/code/botlib/be_aas_route.c"
    "$IOQ3/code/botlib/be_aas_routealt.c"
    "$IOQ3/code/botlib/be_aas_sample.c"
    "$IOQ3/code/botlib/be_ai_char.c"
    "$IOQ3/code/botlib/be_ai_chat.c"
    "$IOQ3/code/botlib/be_ai_gen.c"
    "$IOQ3/code/botlib/be_ai_goal.c"
    "$IOQ3/code/botlib/be_ai_move.c"
    "$IOQ3/code/botlib/be_ai_weap.c"
    "$IOQ3/code/botlib/be_ai_weight.c"
    "$IOQ3/code/botlib/be_ea.c"
    "$IOQ3/code/botlib/be_interface.c"
    "$IOQ3/code/botlib/l_crc.c"
    "$IOQ3/code/botlib/l_libvar.c"
    "$IOQ3/code/botlib/l_log.c"
    "$IOQ3/code/botlib/l_memory.c"
    "$IOQ3/code/botlib/l_precomp.c"
    "$IOQ3/code/botlib/l_script.c"
    "$IOQ3/code/botlib/l_struct.c"

    # renderercommon + renderergl1 (statically linked)
    "$IOQ3/code/renderercommon/tr_font.c"
    "$IOQ3/code/renderercommon/tr_image_bmp.c"
    "$IOQ3/code/renderercommon/tr_image_jpg.c"
    "$IOQ3/code/renderercommon/tr_image_pcx.c"
    "$IOQ3/code/renderercommon/tr_image_png.c"
    "$IOQ3/code/renderercommon/tr_image_pvr.c"
    "$IOQ3/code/renderercommon/tr_image_tga.c"
    "$IOQ3/code/renderercommon/tr_noise.c"
    "$IOQ3/code/renderercommon/puff.c"
    "$IOQ3/code/renderergl1/tr_animation.c"
    "$IOQ3/code/renderergl1/tr_backend.c"
    "$IOQ3/code/renderergl1/tr_bsp.c"
    "$IOQ3/code/renderergl1/tr_cmds.c"
    "$IOQ3/code/renderergl1/tr_curve.c"
    "$IOQ3/code/renderergl1/tr_flares.c"
    "$IOQ3/code/renderergl1/tr_image.c"
    "$IOQ3/code/renderergl1/tr_init.c"
    "$IOQ3/code/renderergl1/tr_light.c"
    "$IOQ3/code/renderergl1/tr_main.c"
    "$IOQ3/code/renderergl1/tr_marks.c"
    "$IOQ3/code/renderergl1/tr_mesh.c"
    "$IOQ3/code/renderergl1/tr_model.c"
    "$IOQ3/code/renderergl1/tr_model_iqm.c"
    "$IOQ3/code/renderergl1/tr_scene.c"
    "$IOQ3/code/renderergl1/tr_shade.c"
    "$IOQ3/code/renderergl1/tr_shade_calc.c"
    "$IOQ3/code/renderergl1/tr_shader.c"
    "$IOQ3/code/renderergl1/tr_shadows.c"
    "$IOQ3/code/renderergl1/tr_sky.c"
    "$IOQ3/code/renderergl1/tr_surface.c"
    "$IOQ3/code/renderergl1/tr_world.c"

    # sys + asm
    "$IOQ3/code/sys/con_log.c"
    "$IOQ3/code/sys/sys_unix.c"
    "$IOQ3/code/asm/ftola.c"
    "$IOQ3/code/asm/snapvector.c"

    # Binned MicroVM backend
    "$ROOT/apps/quake3/binned_main.c"
    "$ROOT/apps/quake3/binned_input.c"
    "$ROOT/apps/quake3/binned_glimp.c"
)

if [ "$TARGET_ARCH" = "x86_64" ]; then
    SOURCES+=("$IOQ3/code/qcommon/vm_x86.c")
fi

# Add internal zlib + jpeg sources
for f in "$IOQ3/code/thirdparty/zlib-1.3.1/"*.c "$IOQ3/code/thirdparty/jpeg-9f/"j*.c; do
    case "$(basename "$f")" in
        jmemansi.c|jmemdos.c|jmemmac.c|jmemname.c|jpegtran.c|cjpeg.c|djpeg.c|rdjpgcom.c|wrjpgcom.c|ckconfig.c|example.c)
            continue ;;
    esac
    SOURCES+=("$f")
done

OBJS=()
COMPILE_JOBS=()

compile_one() {
    local src="$1"
    local obj="$2"
    shift 2
    if [ ! -f "$obj" ] || [ "$src" -nt "$obj" ]; then
        "$MUSL_CC" "${CFLAGS[@]}" "$@" -c "$src" -o "$obj"
    fi
}

MAX_JOBS="$(nproc)"
running=0
fail=0

for src in "${SOURCES[@]}"; do
    rel="${src#$ROOT/}"
    obj="$OBJ_DIR/${rel//\//_}.o"
    OBJS+=("$obj")
    if [ ! -f "$obj" ] || [ "$src" -nt "$obj" ]; then
        "$MUSL_CC" "${CFLAGS[@]}" -c "$src" -o "$obj" &
        running=$((running + 1))
        if [ "$running" -ge "$MAX_JOBS" ]; then
            wait -n || fail=1
            running=$((running - 1))
        fi
    fi
done

# Compile sys_main.c with -Dmain=ioq3_main so our binned_main.c runs as PID 1 first!
SYS_MAIN_SRC="$IOQ3/code/sys/sys_main.c"
SYS_MAIN_OBJ="$OBJ_DIR/sys_main_renamed.o"
OBJS+=("$SYS_MAIN_OBJ")
if [ ! -f "$SYS_MAIN_OBJ" ] || [ "$SYS_MAIN_SRC" -nt "$SYS_MAIN_OBJ" ]; then
    "$MUSL_CC" "${CFLAGS[@]}" -Dmain=ioq3_main -c "$SYS_MAIN_SRC" -o "$SYS_MAIN_OBJ" &
    running=$((running + 1))
fi

# Assemble embedded pak0.pk3 + pak1_binq3.pk3
ASSETS_SRC="$ROOT/apps/quake3/assets_embed.S"
ASSETS_OBJ="$OBJ_DIR/assets_embed.o"
OBJS+=("$ASSETS_OBJ")
if [ ! -f "$ASSETS_OBJ" ] || [ "$ASSETS_SRC" -nt "$ASSETS_OBJ" ] || [ "$PAK0" -nt "$ASSETS_OBJ" ] || [ "$PAK1" -nt "$ASSETS_OBJ" ]; then
    (cd "$ROOT" && "$MUSL_CC" -c "$ASSETS_SRC" -o "$ASSETS_OBJ") &
    running=$((running + 1))
fi

while [ "$running" -gt 0 ]; do
    wait -n || fail=1
    running=$((running - 1))
done
if [ "$fail" -ne 0 ]; then
    echo "ERROR: compilation failed" >&2
    exit 1
fi

"$MUSL_CC" -static -s -o "$OUT_ELF" "${OBJS[@]}" -lm
ls -lh "$OUT_ELF"
file "$OUT_ELF"
