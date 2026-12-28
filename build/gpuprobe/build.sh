#!/bin/sh
# Builds internal/gpuprobe/gpuprobe.gz. See README.md for the inputs.
# usage: build.sh NDK_DIR LIBGPUCOUNTERS_DIR POWERVR_SDK_DIR [OUTPUT [EXTRA_FLAGS]]
set -e
here=$(cd "$(dirname "$0")" && pwd)
ndk=$1 mali=$2 pvr=$3 out=${4:-$here/../../internal/gpuprobe/gpuprobe.gz} extra=$5
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
{
  printf 'static const char third_party_notices[] = R"NOTICE('
  printf 'libGPUCounters - https://github.com/ARM-software/libGPUCounters\n\n'
  tr -d '\r' <"$mali/LICENSE.md"
  printf '\nPVRScope - https://github.com/powervr-graphics/Native_SDK\n\n'
  tr -d '\r' <"$pvr/LICENSE.md"
  printf ')NOTICE";\n'
} >"$work/notices.h"
cxx=$(ls "$ndk"/toolchains/llvm/prebuilt/*/bin/clang++* | head -1)
d=$mali/backend/device/src/device
(
  cd "$work"
  "$cxx" --target=aarch64-linux-android26 -std=c++17 -Os -DNDEBUG -DHWCPIPE_DEVICE_BUILDING=1 $extra \
    -ffunction-sections -fdata-sections -fvisibility=hidden -static-libstdc++ -Wl,--gc-sections -s \
    -I"$work" -I"$mali/backend/device/include" -I"$mali/backend/device/src" -I"$mali/hwcpipe/include" -I"$mali/hwcpipe/src" -I"$pvr/include" \
    "$here/main.cpp" "$mali"/hwcpipe/src/error.cpp "$mali"/hwcpipe/src/hwcpipe/*.cpp "$mali"/hwcpipe/src/hwcpipe/detail/*.cpp \
    "$mali"/hwcpipe/src/hwcpipe/detail/counter_map/*.cpp \
    "$d/detail/get_warp_width.cpp" "$d/error.cpp" "$d/handle.cpp" "$d/hwcnt/backend_type.cpp" "$d/hwcnt/reader.cpp" \
    "$d/hwcnt/sampler/detail/backend.cpp" "$d"/hwcnt/sampler/kinstr_prfcnt/*.cpp "$d/instance.cpp" "$d/num_exec_engines.cpp" "$d/product_id.cpp" \
    "$pvr/lib/Android_arm64-v8a/libPVRScopeDeveloper.a" -ldl -llog -o gpuprobe
)
gzip -9nc "$work/gpuprobe" >"$out"
ls -l "$work/gpuprobe" "$out"
