#!/bin/bash
# Reconstruit le moteur précompilé de topdf v0.2.2 depuis ses sources et compare son empreinte au fichier livré.
# Compilateur identifié dans le fichier livré : rustc 1.100.1 (commit 20ddd01716a87c0fcf06ae4752d85a4abc15bcdf).
# Trois temps : 1. image d'outils (réseau) ; 2. approvisionnement des sources Rust, sans rien exécuter d'elles (réseau) ;
# 3. construction SANS réseau. Rien de privé n'est monté : seulement le code public de topdf, en lecture seule.
set -euo pipefail
S=$1
test -f "$S/internal/docxpdf/wasm/build.sh"
S=$(cd "$S" && pwd -P)
V=$(docker volume create)
trap 'docker volume rm "$V" >/dev/null' EXIT
I=alchidocs-rust-1.100.1
echo "== 1. image d'outils : $(date +%H:%M)"
docker build -q -t $I - <<'D' || exit 1
FROM rust:1.100.1
RUN rustup target add wasm32-unknown-unknown && apt-get update && apt-get install -y --no-install-recommends python3 patch gzip curl ca-certificates && rm -rf /var/lib/apt/lists/*
D
echo "== 2. approvisionnement : $(date +%H:%M)"
MSYS_NO_PATHCONV=1 docker run --rm --memory=4g --cpus=4 -v "$S:/source:ro" -v "$V:/travail" -e CARGO_HOME=/travail/cargo -e CARGO_TARGET_DIR=/travail/target $I sh -eu -c '
  rm -rf /travail/docxpdf && mkdir -p /travail/docxpdf "$CARGO_TARGET_DIR" && cp -r /source/internal/docxpdf/wasm /travail/docxpdf/wasm && chmod -R u+w /travail/docxpdf
  cd /travail/docxpdf/wasm && mkdir -p _scratch
  get() { file="$CARGO_TARGET_DIR/$1.crate"; [ -f "$file" ] || curl -sSfL "https://static.crates.io/crates/${1%-*}/$1.crate" -o "$file"; echo "$2  $file" | sha256sum -c --quiet; rm -rf "_scratch/$1"; tar -xzf "$file" -C _scratch; patch -s -p1 -d "_scratch/$1" <"${1%%-*}.patch"; }
  get docxide-pdf-0.23.3 fa7196d37fb217cf513fda7b9548e7e93effdca36bc2779c7eb80849dac8d840
  get roxmltree-0.21.3 4a9cd7b33b8883867a277a43930e18c9ba8a6e0c4950fddc95e4bab50609787a
  cargo fetch --locked
  echo "bibliothèques Rust approvisionnées : $(ls /travail/cargo/registry/cache/*/ | wc -l)"
' || exit 1
echo "== 3. construction sans réseau : $(date +%H:%M)"
MSYS_NO_PATHCONV=1 docker run --rm --network none --memory=6g --cpus=4 -v "$S:/source:ro" -v "$V:/travail" -e CARGO_HOME=/travail/cargo -e CARGO_TARGET_DIR=/travail/target -e CARGO_NET_OFFLINE=true -e LC_ALL=C $I sh -eu -c '
  cd /travail/docxpdf/wasm; rustc -Vv | head -4; gzip --version | head -1; python3 --version
  sh build.sh
  echo "moteur reconstruit (brut)     : $(sha256sum "$CARGO_TARGET_DIR/guarded.wasm" | cut -c1-64)"
  echo "moteur livré (brut)           : $(gzip -dc /source/internal/docxpdf/docxide.wasm.gz | sha256sum | cut -c1-64)"
  echo "moteur reconstruit (compressé): $(sha256sum ../docxide.wasm.gz | cut -c1-64)"
  echo "moteur livré (compressé)      : $(sha256sum /source/internal/docxpdf/docxide.wasm.gz | cut -c1-64)"
  echo "43cf5bf413756254f7a2b731fbaed7de3de4afb34fa22a1e50110378759753fa  $CARGO_TARGET_DIR/guarded.wasm" | sha256sum -c -
  echo "2dc14d3bf858b6b3dec0da33ad8dad67fcfec1ca18a07e99d0fb0686350c3cb1  ../docxide.wasm.gz" | sha256sum -c -
  cmp ../docxide.wasm.gz /source/internal/docxpdf/docxide.wasm.gz
  gzip -dc /source/internal/docxpdf/docxide.wasm.gz | cmp - "$CARGO_TARGET_DIR/guarded.wasm"
  cmp LICENSES.txt /source/internal/docxpdf/wasm/LICENSES.txt
'
echo "Moteur brut, archive et licences identiques."
