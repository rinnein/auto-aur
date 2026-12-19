#!/usr/bin/env bash
set -euo pipefail

UPSTREAM_TAG="${UPSTREAM_TAG:?UPSTREAM_TAG must be set (e.g. v0.3.0)}"
OUT_DIR="${OUT_DIR:-/work/dist}"
CARGO_HOME_MOUNT="${CARGO_HOME_MOUNT:-}"

VERSION="${UPSTREAM_TAG#v}"
PKGNAME="whisrs-vulkan-bin"

pacman -Syu --noconfirm --needed \
  git curl ca-certificates rust clang cmake pkgconf alsa-lib libxkbcommon \
  vulkan-headers vulkan-icd-loader shaderc spirv-headers
rm -rf /var/cache/pacman/pkg/*

id -u builder >/dev/null 2>&1 || useradd -m builder

BUILD_DIR="/build"
rm -rf "${BUILD_DIR}"
mkdir -p "${BUILD_DIR}" "${OUT_DIR}"

# glslang 16.7+ (shaderc 2026.5) rejects duplicate OpExecutionMode RoundingModeRTE
# when ggml's unguarded rte.glsl is included twice in copy_to_quant.comp.
mkdir -p "${BUILD_DIR}/glslc-wrap"
cat > "${BUILD_DIR}/glslc-wrap/glslc" <<'WRAP_EOF'
#!/usr/bin/env bash
set -euo pipefail

real="/usr/bin/glslc"
args=("$@")
input_index=-1
output=""
skip_next=0
for i in "${!args[@]}"; do
  arg="${args[$i]}"
  if [[ "${skip_next}" == 1 ]]; then
    skip_next=0
    continue
  fi
  case "${arg}" in
    -o) skip_next=1; output="${args[$((i + 1))]:-}" ;;
    -o*) output="${arg#-o}" ;;
    -MF|-MT|-I|-D|-U|-x|--target-env|--target-spv|-fshader-stage|-fentry-point|-std)
      skip_next=1 ;;
    -*) ;;
    *) [[ "${input_index}" -lt 0 ]] && input_index=$i ;;
  esac
done

if [[ "${input_index}" -lt 0 || -z "${output}" || "${output}" == "-" ]]; then
  exec "${real}" "$@"
fi

input="${args[$input_index]}"
source_dir="$(cd "$(dirname "${input}")" && pwd -P)"
if [[ ! -f "${source_dir}/rte.glsl" ]] || grep -q '^#ifndef' "${source_dir}/rte.glsl"; then
  exec "${real}" "$@"
fi

key="$(printf '%s' "${source_dir}" | sha256sum | cut -c1-16)"
output_dir="$(cd "$(dirname "${output}")" && pwd -P)"
mirror="${output_dir}/guarded-shaders-${key}"
if [[ ! -f "${mirror}/.complete" ]]; then
  staging="$(mktemp -d "${output_dir}/guarded-shaders-${key}.XXXXXX")"
  cp -R "${source_dir}/." "${staging}/"
  {
    printf '#ifndef GGML_VULKAN_RTE_GLSL_GUARD\n#define GGML_VULKAN_RTE_GLSL_GUARD\n'
    cat "${source_dir}/rte.glsl"
    printf '\n#endif\n'
  } > "${staging}/rte.glsl"
  touch "${staging}/.complete"
  if ! mv -T "${staging}" "${mirror}" 2>/dev/null; then
    rm -rf "${staging}"
  fi
fi

args[$input_index]="${mirror}/$(basename "${input}")"
exec "${real}" "${args[@]}"
WRAP_EOF
chmod 755 "${BUILD_DIR}/glslc-wrap/glslc"

CARGO_DIR="/home/builder/.cargo"
if [[ -n "${CARGO_HOME_MOUNT}" ]]; then
  mkdir -p "${CARGO_HOME_MOUNT}"
  chown -R builder:builder "${CARGO_HOME_MOUNT}"
  CARGO_DIR="${CARGO_HOME_MOUNT}"
fi

cat > "${BUILD_DIR}/PKGBUILD" <<EOF
pkgname=${PKGNAME}
pkgver=${VERSION}
pkgrel=1
pkgdesc="Linux-first voice-to-text dictation tool, written in Rust (Vulkan, prebuilt binary)"
arch=('x86_64')
url='https://github.com/y0sif/whisrs'
license=('MIT')
depends=('gcc-libs' 'alsa-lib' 'libxkbcommon' 'vulkan-icd-loader' 'vulkan-driver')
provides=('whisrs')
conflicts=('whisrs' 'whisrs-git')
options=('!lto' '!debug')
_upstream_tag='${UPSTREAM_TAG}'
source=("whisrs-\${pkgver}.tar.gz::https://github.com/y0sif/whisrs/archive/refs/tags/\${_upstream_tag}.tar.gz")
sha256sums=('SKIP')
EOF

cat >> "${BUILD_DIR}/PKGBUILD" <<'EOF'

prepare() {
  cd "whisrs-${pkgver}"
  cargo fetch --locked --target "$(rustc -vV | sed -n 's/host: //p')"
}

build() {
  cd "whisrs-${pkgver}"
  export GGML_NATIVE=OFF
  export CMAKE_PROGRAM_PATH="/build/glslc-wrap"
  export PATH="/build/glslc-wrap:${PATH}"
  export TRANSCRIBE_CMAKE_ARGS="-DGGML_NATIVE=OFF -DCMAKE_PROGRAM_PATH=/build/glslc-wrap"

  local rc=0
  cargo build --frozen --release --features vulkan || rc=$?
  if [[ "${rc}" -ne 0 ]]; then
    find target/release/build -type f -name output 2>/dev/null | while IFS= read -r out; do
      if grep -q 'cannot compile' "${out}"; then
        echo "=== ${out} ===" >&2
        grep -A 6 'cannot compile' "${out}" | head -n 60 >&2
      fi
    done
    return "${rc}"
  fi
}

package() {
  cd "whisrs-${pkgver}"

  install -Dm755 target/release/whisrs "${pkgdir}/usr/bin/whisrs"
  install -Dm755 target/release/whisrsd "${pkgdir}/usr/bin/whisrsd"
  install -Dm755 target/release/whisrs-engine "${pkgdir}/usr/bin/whisrs-engine"

  install -Dm644 contrib/whisrs.1 "${pkgdir}/usr/share/man/man1/whisrs.1"
  install -Dm644 contrib/whisrsd.1 "${pkgdir}/usr/share/man/man1/whisrsd.1"

  install -Dm644 contrib/70-whisrs.rules "${pkgdir}/usr/lib/udev/rules.d/70-whisrs.rules"
  install -Dm644 contrib/whisrs.service "${pkgdir}/usr/lib/systemd/user/whisrs.service"

  install -Dm644 LICENSE "${pkgdir}/usr/share/licenses/${pkgname}/LICENSE"
}
EOF

chown -R builder:builder "${BUILD_DIR}"

su builder -c "cd '${BUILD_DIR}' && HOME=/home/builder CARGO_HOME='${CARGO_DIR}' PKGEXT='.pkg.tar.zst' makepkg -d --noconfirm"

PKG_FILE="${BUILD_DIR}/${PKGNAME}-${VERSION}-1-x86_64.pkg.tar.zst"
if [[ ! -f "${PKG_FILE}" ]]; then
  echo "expected package not found: ${PKG_FILE}" >&2
  ls -la "${BUILD_DIR}" >&2
  exit 1
fi

echo "=== .PKGINFO ==="
bsdtar -xOf "${PKG_FILE}" .PKGINFO

echo "=== package files ==="
PKG_LIST="$(bsdtar -tf "${PKG_FILE}")"
printf '%s\n' "${PKG_LIST}"

for want in \
  usr/bin/whisrs \
  usr/bin/whisrsd \
  usr/bin/whisrs-engine \
  usr/share/man/man1/whisrs.1.gz \
  usr/share/man/man1/whisrsd.1.gz \
  usr/lib/udev/rules.d/70-whisrs.rules \
  usr/lib/systemd/user/whisrs.service \
  "usr/share/licenses/${PKGNAME}/LICENSE"; do
  if ! grep -Fxq "${want}" <<<"${PKG_LIST}"; then
    echo "missing expected file in package: ${want}" >&2
    exit 1
  fi
done

echo "=== dynamic linkage ==="
BIN_DIR="${BUILD_DIR}/pkg/${PKGNAME}/usr/bin"
LDD_OUT=""
for bin in "${BIN_DIR}/whisrs" "${BIN_DIR}/whisrsd" "${BIN_DIR}/whisrs-engine"; do
  echo "--- ldd ${bin} ---"
  out="$(ldd "${bin}")"
  printf '%s\n' "${out}"
  LDD_OUT+="${out}"$'\n'
done

if grep -q 'not found' <<<"${LDD_OUT}"; then
  echo "unresolved shared library in vulkan build" >&2
  exit 1
fi
grep -q 'libvulkan\.so' <<<"${LDD_OUT}"

cp -f "${PKG_FILE}" "${OUT_DIR}/"
ls -lh "${OUT_DIR}/$(basename "${PKG_FILE}")"
