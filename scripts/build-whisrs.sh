#!/usr/bin/env bash
set -euo pipefail

BACKEND="${BACKEND:?BACKEND must be set (vulkan or cuda)}"
UPSTREAM_TAG="${UPSTREAM_TAG:?UPSTREAM_TAG must be set (e.g. v0.3.0)}"
OUT_DIR="${OUT_DIR:-/work/dist}"
CUDA_ARCH="${CUDA_ARCH:-75;80;86;89;90;120}"
CARGO_HOME_MOUNT="${CARGO_HOME_MOUNT:-}"

VERSION="${UPSTREAM_TAG#v}"
PKGNAME="whisrs-${BACKEND}-bin"

case "${BACKEND}" in
  vulkan)
    DESC_SUFFIX="Vulkan, prebuilt binary"
    DEPENDS_LINE="('gcc-libs' 'alsa-lib' 'libxkbcommon' 'vulkan-icd-loader' 'vulkan-driver')"
    EXTRA_PKGS=(vulkan-headers vulkan-icd-loader shaderc spirv-headers)
    ;;
  cuda)
    DESC_SUFFIX="NVIDIA CUDA, prebuilt binary"
    DEPENDS_LINE="('gcc-libs' 'alsa-lib' 'libxkbcommon' 'cuda' 'nvidia-utils')"
    EXTRA_PKGS=(cuda)
    ;;
  *)
    echo "unsupported BACKEND: ${BACKEND}" >&2
    exit 1
    ;;
esac

pacman -Syu --noconfirm --needed \
  git curl ca-certificates rust clang cmake pkgconf alsa-lib libxkbcommon \
  "${EXTRA_PKGS[@]}"
rm -rf /var/cache/pacman/pkg/*

id -u builder >/dev/null 2>&1 || useradd -m builder

BUILD_DIR="/build"
rm -rf "${BUILD_DIR}"
mkdir -p "${BUILD_DIR}" "${OUT_DIR}"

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
pkgdesc="Linux-first voice-to-text dictation tool, written in Rust (${DESC_SUFFIX})"
arch=('x86_64')
url='https://github.com/y0sif/whisrs'
license=('MIT')
depends=${DEPENDS_LINE}
provides=('whisrs')
conflicts=('whisrs' 'whisrs-git')
options=('!lto' '!debug')
_backend='${BACKEND}'
_upstream_tag='${UPSTREAM_TAG}'
_cuda_arch='${CUDA_ARCH}'
source=("whisrs-\${pkgver}.tar.gz::https://github.com/y0sif/whisrs/archive/refs/tags/\${_upstream_tag}.tar.gz")
sha256sums=('SKIP')
EOF

cat >> "${BUILD_DIR}/PKGBUILD" <<'EOF'

prepare() {
  cd "whisrs-${pkgver}"
  cargo fetch --locked --target "$(rustc -vV | sed -n 's/host: //p')"
}

_cuda_env() {
  # /etc/profile.d/cuda.sh calls append_path, which only /etc/profile defines.
  append_path() { [[ ":$PATH:" == *":$1:"* ]] || PATH="${PATH:+$PATH:}$1"; }
  [[ -r /etc/profile.d/cuda.sh ]] && source /etc/profile.d/cuda.sh
  unset -f append_path

  export CUDA_PATH=/opt/cuda
  export PATH="/opt/cuda/bin:$PATH"
  export CMAKE_CUDA_ARCHITECTURES="${_cuda_arch}"
  export CMAKE_CUDA_FLAGS="-Xcompiler=-fPIC,-fstack-protector-strong,-fstack-clash-protection,-fcf-protection,-U_FORTIFY_SOURCE,-D_FORTIFY_SOURCE=3"
  export TRANSCRIBE_CMAKE_ARGS="-DGGML_NATIVE=OFF -DCMAKE_CUDA_FLAGS=${CMAKE_CUDA_FLAGS} -DCMAKE_CUDA_ARCHITECTURES=${_cuda_arch}"
  # Cap nvcc parallel jobs to stay within 7 GB runner RAM.
  export CMAKE_BUILD_PARALLEL_LEVEL=2
  # transcribe-cpp-sys omits ggml-cuda's libs; stubs lets libcuda link without an NVIDIA driver.
  export RUSTFLAGS="${RUSTFLAGS:-} -Clink-arg=-L/opt/cuda/lib64 -Clink-arg=-L/opt/cuda/lib64/stubs -Clink-arg=-lcudart -Clink-arg=-lcublas -Clink-arg=-lcublasLt -Clink-arg=-lcuda"
}

build() {
  cd "whisrs-${pkgver}"
  export GGML_NATIVE=OFF
  if [[ "${_backend}" == "cuda" ]]; then
    (_cuda_env; cargo build --frozen --release --features cuda)
  else
    export TRANSCRIBE_CMAKE_ARGS="-DGGML_NATIVE=OFF"
    cargo build --frozen --release --features "${_backend}"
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
  usr/share/man/man1/whisrs.1 \
  usr/share/man/man1/whisrsd.1 \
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
  if [[ "${BACKEND}" == "cuda" ]]; then
    out="$(LD_LIBRARY_PATH="/opt/cuda/lib64${LD_LIBRARY_PATH:+:${LD_LIBRARY_PATH}}" ldd "${bin}")"
  else
    out="$(ldd "${bin}")"
  fi
  printf '%s\n' "${out}"
  LDD_OUT+="${out}"$'\n'
done

if [[ "${BACKEND}" == "cuda" ]]; then
  if grep 'not found' <<<"${LDD_OUT}" | grep -v 'libcuda\.so\.1'; then
    echo "unexpected unresolved shared library in cuda build" >&2
    exit 1
  fi
  grep -q 'libcudart\.so' <<<"${LDD_OUT}"
  grep -q 'libcublas\.so' <<<"${LDD_OUT}"
else
  if grep -q 'not found' <<<"${LDD_OUT}"; then
    echo "unresolved shared library in ${BACKEND} build" >&2
    exit 1
  fi
  grep -q 'libvulkan\.so' <<<"${LDD_OUT}"
fi

cp -f "${PKG_FILE}" "${OUT_DIR}/"
ls -lh "${OUT_DIR}/$(basename "${PKG_FILE}")"
