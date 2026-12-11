#!/usr/bin/env bash
# Build-time adapter only. The resulting library is bundled in the APK.
set -euo pipefail
mode=$1
out=$2
root=$(cd "$(dirname "$0")/../.." && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$root/command"
if [[ "$mode" == host ]]; then
  case "$(uname -s)" in
    Linux) host=linux; name=libgnss_pairing.so ;;
    Darwin) host=darwin; name=libgnss_pairing.dylib ;;
    *) echo "Use the Android emulator for pairing verification on this host." >&2; exit 1 ;;
  esac
  export CGO_ENABLED=1
  export CGO_CFLAGS="-I${JAVA_HOME:?}/include -I$JAVA_HOME/include/$host"
  go build -buildvcs=false -tags pairingjni -buildmode=c-shared -o "$out/$name" ./cmd/pairing-jni
  rm -f "$out/${name%.*}.h"
  exit
fi
[[ "$mode" == android ]]
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
ndk="$sdk/ndk/28.2.13676358"
case "$(uname -s)" in
  Linux) host=linux-x86_64 ;;
  Darwin) host=darwin-x86_64 ;;
  MINGW*|MSYS*) host=windows-x86_64 ;;
  *) echo "Unsupported NDK build host." >&2; exit 1 ;;
esac
bin="$ndk/toolchains/llvm/prebuilt/$host/bin"
if [[ ! -d "$bin" ]]; then
  echo "Android SDK NDK 28.2.13676358 is required to build pairing." >&2
  exit 1
fi

# ksf v0.5.0 infers a 32-bit int for two format arguments in error messages.
# Copy the checksum-verified module into a scratch build, changing those
# arguments only. Go's portable Command build uses the original dependency.
patchdir=$(mktemp -d)
trap 'rm -rf "$patchdir"' EXIT
original=$(go mod download -json github.com/bytemare/ksf | python3 -c 'import json,sys; m=json.load(sys.stdin); assert m["Version"]=="v0.5.0"; print(m["Dir"])')
mkdir "$patchdir/ksf"
cp -R "$original/." "$patchdir/ksf/"
chmod -R u+w "$patchdir/ksf"
python3 - "$patchdir/ksf/argon2id/argon2.go" <<'PY'
import pathlib, sys
file = pathlib.Path(sys.argv[1])
source = file.read_text()
before = ", ErrParameterValue, math.MaxUint32)"
if source.count(before) != 2:
    raise SystemExit("Unexpected pinned Argon2id diagnostic source")
file.write_text(source.replace(before, ", ErrParameterValue, uint64(math.MaxUint32))"))
PY
cp go.mod "$patchdir/ndk.mod"
cp go.sum "$patchdir/ndk.sum"
go mod edit -modfile="$patchdir/ndk.mod" -replace="github.com/bytemare/ksf=$patchdir/ksf"

for entry in "arm64 aarch64-linux-android arm64-v8a" "arm armv7a-linux-androideabi armeabi-v7a" "386 i686-linux-android x86" "amd64 x86_64-linux-android x86_64"; do
  read -r arch target abi <<< "$entry"
  flags=()
  if [[ "$arch" == arm || "$arch" == 386 ]]; then flags=(-modfile="$patchdir/ndk.mod"); fi
  compiler="$bin/${target}26-clang"
  if [[ "$host" == windows-* ]]; then compiler="$compiler.cmd"; fi
  install -d "$out/$abi"
  env CGO_ENABLED=1 GOOS=android GOARCH="$arch" CC="$compiler" CGO_LDFLAGS="-Wl,-z,max-page-size=16384" \
    go build "${flags[@]}" -buildvcs=false -tags pairingjni -buildmode=c-shared -o "$out/$abi/libgnss_pairing.so" ./cmd/pairing-jni
  rm -f "$out/$abi/libgnss_pairing.h"
  "$bin/llvm-readelf" -lW "$out/$abi/libgnss_pairing.so" | awk -v abi="$abi" '
    /LOAD/ {count++; if ($NF != "0x4000") bad=1}
    END {if (bad || !count) exit 1; print abi " API 26, all LOAD segments 16 KB aligned"}'
done
