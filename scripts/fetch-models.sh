#!/usr/bin/env bash

set -euo pipefail

MANIFEST="models/manifest.json"
MODELS_DIR_ARG=""
FORCE=0
ORT_ONLY=0
ORT_VERSION="1.32.0"
ORT_SHA256=""
PROFILE="${MODEL_PROFILE:-}"
LIB_DIR="lib"

PARTIAL=""
ORT_TMP=""
ORT_STAGE=""

usage() {
  cat <<'EOF'
Usage: scripts/fetch-models.sh [OPTIONS]

Download the ONNX models declared in a manifest, verify their SHA-256
digests, and install them for the engine. Model URLs must be absolute
https:// URLs. Models whose source type is "local" are never downloaded:
the script only reports whether the file is present. Re-running the script
is cheap: files already present with a matching digest are skipped.

Options:
  --manifest PATH    manifest file to read (default: models/manifest.json)
  --dir DIR          directory to install models into
                     (default: $MODELS_DIR when set, otherwise ./assets/models)
  --force            download even when the file is already present
  --ort-only         download ONNX Runtime into ./lib and skip the models
  --ort-version VER  ONNX Runtime version to download (default: 1.32.0)
  --ort-sha256 HEX   SHA-256 of the ONNX Runtime wheel; overrides the
                     pinned digest
  --profile NAME     download only the models in this manifest profile
  --help             print this help and exit

Environment:
  MODELS_DIR         default value for --dir
  MODEL_PROFILE      default value for --profile
  ORT_LIB            path to an ONNX Runtime shared library. When set, the
                     engine loads that library instead of lib/libonnxruntime.*;
                     this script never writes ORT_LIB. Use --ort-only to
                     install the bundled library into ./lib.
  FETCH_MODELS_ALLOW_LOCAL_URLS
                     test-only escape hatch. When set to 1, file:// and
                     http:// model URLs are accepted as well. The default
                     (unset) accepts only absolute https:// URLs.

--ort-only downloads the ONNX Runtime PyPI wheel for the host OS and
architecture: macOS arm64 and Linux x86_64/aarch64 at 1.32.0 by default,
and macOS x86_64 (Intel) only at 1.23.2 (use --ort-version 1.23.2). The
previous 1.31.1 wheels remain available with --ort-version 1.31.1. It
extracts the libonnxruntime shared libraries and symlinks into ./lib,
replacing existing files atomically, and verifies that libonnxruntime.dylib
(macOS) or libonnxruntime.so (Linux) exists. The downloaded archive is
checked against a pinned SHA-256 digest before extraction; unlisted versions
have no pinned wheel, so set ORT_LIB to an existing library instead. Re-run
with --force to replace an existing install.

Exit status: 0 on success, 1 on download or verification failure, 2 on
usage errors.
EOF
}

info() {
  printf 'fetch-models: %s\n' "$*"
}

fail() {
  printf 'fetch-models: error: %s\n' "$*" >&2
  exit 1
}

report_mismatch() {
  printf 'fetch-models: error: %s: sha256 mismatch\n' "$1" >&2
  printf '  expected: %s\n  actual:   %s\n' "$2" "$3" >&2
}

require_tools() {
  local tool
  for tool in "$@"; do
    if ! command -v "$tool" >/dev/null 2>&1; then
      fail "$tool is required but was not found in PATH"
    fi
  done
}

cleanup() {
  if [ -n "$PARTIAL" ]; then
    rm -f -- "$PARTIAL"
  fi
  if [ -n "$ORT_TMP" ]; then
    rm -rf -- "$ORT_TMP"
  fi
  if [ -n "$ORT_STAGE" ]; then
    rm -rf -- "$ORT_STAGE"
  fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

curl_fetch() {
  local url="$1" out="$2" proto verbosity
  proto=(--proto '=https' --proto-redir '=https')
  if [ "${FETCH_MODELS_ALLOW_LOCAL_URLS:-}" = "1" ]; then
    proto=(--proto '=https,http,file' --proto-redir '=https,http,file')
  fi
  verbosity=(-sS)
  if [ -t 2 ]; then
    verbosity=(--progress-bar)
  fi
  curl --fail --location --retry 3 --retry-connrefused \
    --connect-timeout 30 --max-time 600 --globoff \
    "${proto[@]}" "${verbosity[@]}" -o "$out" -- "$url"
}

HASH=""
hash_file() {
  local out
  if command -v sha256sum >/dev/null 2>&1; then
    out="$(sha256sum -- "$1")" || fail "failed to hash $1"
  elif command -v shasum >/dev/null 2>&1; then
    out="$(shasum -a 256 -- "$1")" || fail "failed to hash $1"
  else
    fail "no SHA-256 tool found: install sha256sum (coreutils) or shasum"
  fi
  HASH="$(printf '%s' "${out%% *}" | tr 'A-F' 'a-f')"
}

validate_sha256() {
  case "$1" in
    "" | *[!0-9a-fA-F]*) fail "$2: manifest sha256 is not hexadecimal: \"$1\"" ;;
  esac
  if [ "${#1}" -ne 64 ]; then
    fail "$2: manifest sha256 must be 64 hex characters, got ${#1}"
  fi
}

check_hash() {
  local file="$1" want="$2" label="$3" want_lc
  validate_sha256 "$want" "$label"
  want_lc="$(printf '%s' "$want" | tr 'A-F' 'a-f')"
  hash_file "$file"
  [ "$HASH" = "$want_lc" ]
}

pinned_ort() {
  case "$1" in
    onnxruntime-1.32.0-cp312-cp312-macosx_14_0_arm64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/6f/a4/480cd367bc135dd9951c89d461cc6af6be9302cd2ce91e231f6cb0e7ee1b/onnxruntime-1.32.0-cp312-cp312-macosx_14_0_arm64.whl" \
        "d52510bbbcc880c13b826f7d75cdf33ac5cf0bb864d960000fc29ce73f0cb83e"
      ;;
    onnxruntime-1.32.0-cp312-cp312-manylinux_2_28_x86_64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/a3/81/55845186c20cba59f614991f4065dea148e48eeb9749893768c85ce64327/onnxruntime-1.32.0-cp312-cp312-manylinux_2_28_x86_64.whl" \
        "99e1074c4b2197accd5073052a465361be17b89c093b8ffb6e6bd8f986c52df8"
      ;;
    onnxruntime-1.32.0-cp312-cp312-manylinux_2_28_aarch64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/4a/8f/1e43fb994513c7c7a9c6965272ef89d963c1bd4080993a6267bf913701d1/onnxruntime-1.32.0-cp312-cp312-manylinux_2_28_aarch64.whl" \
        "e36c187006e7a7c8b8d6d57f1a209dd63f52430dca6c282b177718ad6b841054"
      ;;
    onnxruntime-1.31.1-cp312-cp312-macosx_14_0_arm64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/0e/f7/cecc0efeeea83bff2f7789ae1b80f27fa0f0210d6d9d66d1f0031a6b5e47/onnxruntime-1.31.1-cp312-cp312-macosx_14_0_arm64.whl" \
        "96dd2564b10ea7153ad9c207e7cd8e5917cb3ba521e0e0a62ac03486fdc8d56c"
      ;;
    onnxruntime-1.31.1-cp312-cp312-manylinux_2_28_x86_64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/eb/27/c6a823bac55b2977bea2027c3ec9393a2c1002cb9a09eb40354563e02730/onnxruntime-1.31.1-cp312-cp312-manylinux_2_28_x86_64.whl" \
        "1f3dea47f2f0e5117c2404cea7d21fd253ae7836a3bf167a501cdfbb2600d536"
      ;;
    onnxruntime-1.31.1-cp312-cp312-manylinux_2_28_aarch64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/ba/e4/1ed1a7a5f4702d899091fa2b976d377995250c307326ec8dc9ae6378aa13/onnxruntime-1.31.1-cp312-cp312-manylinux_2_28_aarch64.whl" \
        "0b9a492176886992e0e875f06bc0367e333f5fff11711a2d642e18b02f3009cc"
      ;;
    onnxruntime-1.23.2-cp312-cp312-macosx_13_0_x86_64.whl)
      printf '%s\n%s\n' \
        "https://files.pythonhosted.org/packages/91/9d/a81aafd899b900101988ead7fb14974c8a58695338ab6a0f3d6b0100f30b/onnxruntime-1.23.2-cp312-cp312-macosx_13_0_x86_64.whl" \
        "218295a8acae83905f6f1aed8cacb8e3eb3bd7513a13fe4ba3b2664a19fc4a6b"
      ;;
    *)
      return 1
      ;;
  esac
}

install_mode() {
  local mask
  mask="$(umask)"
  printf '%03o' "$(( 0666 & ~8#$mask ))"
}

fetch_models() {
  local records id file sha type url dest tmp
  require_tools curl python3

  if [ ! -f "$MANIFEST" ]; then
    fail "manifest not found: $MANIFEST (pass --manifest PATH)"
  fi

  if ! records="$(python3 - "$MANIFEST" "$PROFILE" <<'PY'
import json
import os
import sys
from urllib.parse import urlsplit

path = sys.argv[1]
profile = sys.argv[2] if len(sys.argv) > 2 else ""
allow_local = os.environ.get("FETCH_MODELS_ALLOW_LOCAL_URLS") == "1"


def die(message):
    sys.exit(f"{path}: {message}")


try:
    with open(path, encoding="utf-8-sig") as fh:
        manifest = json.load(fh)
except (OSError, ValueError) as err:
    die(str(err))

models = manifest.get("models")
if not isinstance(models, list):
    die("missing models list")

if profile:
    profiles = manifest.get("profiles")
    if not isinstance(profiles, dict) or profile not in profiles:
        die(f"unknown profile {profile!r}")
    wanted = profiles[profile].get("models") if isinstance(profiles[profile], dict) else None
    if not isinstance(wanted, list) or not wanted:
        die(f"profile {profile!r} has no models")
    wanted_set = set(wanted)
    models = [model for model in models if isinstance(model, dict) and model.get("id") in wanted_set]

rows = []
seen = set()
for model in models:
    if not isinstance(model, dict):
        die("model entry is not an object")
    model_id = model.get("id")
    if not isinstance(model_id, str) or not model_id:
        die("model entry with empty or non-string id")
    if any(ch in model_id for ch in "\t\r\n"):
        die(f"model {model_id!r}: id must not contain tabs or newlines")
    if model_id in seen:
        die(f"duplicate model id {model_id!r}")
    seen.add(model_id)

    source = model.get("source")
    if not isinstance(source, dict):
        source = {}
    source_type = source.get("type")
    if source_type not in ("hf", "release", "local"):
        die(f"model {model_id!r}: invalid source type {source_type!r}")

    file_name = model.get("file")
    if (not isinstance(file_name, str) or
            file_name in ("", ".", "..") or
            "/" in file_name or
            any(ch in file_name for ch in "\t\r\n") or
            not file_name.lower().endswith(".onnx")):
        die(f"model {model_id!r}: invalid file name {file_name!r} "
            "(must be a bare *.onnx file name)")

    sha = model.get("sha256")
    if (not isinstance(sha, str) or len(sha) != 64 or
            any(ch not in "0123456789abcdefABCDEF" for ch in sha)):
        die(f"model {model_id!r}: invalid sha256 {sha!r} "
            "(must be 64 hex characters)")

    url = source.get("url") or ""
    if not isinstance(url, str) or any(ch in url for ch in "\t\r\n"):
        die(f"model {model_id!r}: invalid source url")
    if source_type in ("hf", "release"):
        if not url:
            die(f"model {model_id!r}: source type {source_type!r} requires a url")
        if url.startswith("-"):
            die(f"model {model_id!r}: url must not start with '-': {url!r}")
        parts = urlsplit(url)
        if parts.scheme == "https" and parts.netloc:
            pass
        elif allow_local and parts.scheme in ("file", "http"):
            pass
        else:
            hint = ""
            if not allow_local:
                hint = (" (set FETCH_MODELS_ALLOW_LOCAL_URLS=1 to allow "
                        "file:// and http:// for tests)")
            die(f"model {model_id!r}: url must be an absolute https:// url{hint}")

    rows.append((model_id, file_name, sha, source_type, url))

for row in rows:
    print("\t".join(row))
PY
)"; then
    fail "could not parse manifest: $MANIFEST"
  fi

  if ! mkdir -p -- "$DIR"; then
    fail "could not create model directory: $DIR"
  fi

  while IFS=$'\t' read -r id file sha type url; do
    [ -n "$id" ] || continue
    dest="$DIR/$file"
    case "$type" in
      hf | release)
        if [ -e "$dest" ] && [ "$FORCE" -eq 0 ]; then
          if check_hash "$dest" "$sha" "model $id ($file)"; then
            info "model $id: up to date, skipping $file"
            continue
          fi
          report_mismatch "model $id ($dest)" "$sha" "$HASH"
          fail "delete the file or re-run with --force to re-download it"
        fi
        if ! tmp="$(mktemp -- "$dest.partial.XXXXXX")"; then
          fail "model $id: could not create a temporary file next to $dest"
        fi
        PARTIAL="$tmp"
        info "model $id: downloading $url"
        if ! curl_fetch "$url" "$tmp"; then
          fail "model $id: download failed: $url"
        fi
        if ! check_hash "$tmp" "$sha" "model $id ($file)"; then
          report_mismatch "model $id ($url)" "$sha" "$HASH"
          rm -f -- "$tmp"
          PARTIAL=""
          exit 1
        fi
        chmod -- "$(install_mode)" "$tmp" ||
          fail "model $id: could not set permissions on $tmp"
        mv -f -- "$tmp" "$dest"
        PARTIAL=""
        info "model $id: installed $file"
        ;;
      local)
        if [ -e "$dest" ]; then
          info "model $id: local file present, skipping $file"
        else
          info "model $id: local file missing, skipping $dest (user-provided)"
        fi
        ;;
      *)
        fail "model $id: unsupported source type \"$type\""
        ;;
    esac
  done <<<"$records"
}

fetch_ort() {
  local os arch asset libname sha url tmp src stage entry pinned versioned
  require_tools curl python3

  os="$(uname -s)"
  arch="$(uname -m)"
  case "$os/$arch" in
    Darwin/arm64 | Darwin/aarch64)
      asset="onnxruntime-${ORT_VERSION}-cp312-cp312-macosx_14_0_arm64.whl"
      libname="libonnxruntime.dylib"
      ;;
    Darwin/x86_64)
      asset="onnxruntime-${ORT_VERSION}-cp312-cp312-macosx_13_0_x86_64.whl"
      libname="libonnxruntime.dylib"
      ;;
    Linux/x86_64)
      asset="onnxruntime-${ORT_VERSION}-cp312-cp312-manylinux_2_28_x86_64.whl"
      libname="libonnxruntime.so"
      ;;
    Linux/aarch64 | Linux/arm64)
      asset="onnxruntime-${ORT_VERSION}-cp312-cp312-manylinux_2_28_aarch64.whl"
      libname="libonnxruntime.so"
      ;;
    *)
      fail "unsupported platform $os/$arch (supported: macOS arm64, Linux x86_64/aarch64; macOS x86_64 only up to ONNX Runtime 1.23.2)"
      ;;
  esac

  target="$LIB_DIR/$libname"
  if [ -f "$target" ] || [ -L "$target" ]; then
    if [ "$FORCE" -eq 0 ]; then
      info "onnxruntime: found $target, skipping (use --force to re-download)"
      return 0
    fi
  fi
  if [ "$os/$arch" = "Darwin/x86_64" ] && [ "$ORT_VERSION" != "1.23.2" ]; then
    fail "ONNX Runtime ${ORT_VERSION} has no macOS x86_64 (Intel) build: Intel support ended after 1.23.2; re-run with --ort-version 1.23.2 or set ORT_LIB to an existing library"
  fi

  if ! pinned="$(pinned_ort "$asset")"; then
    fail "onnxruntime ${ORT_VERSION}: no pinned wheel for $asset; set ORT_LIB to an existing library or pass --ort-version 1.32.0"
  fi
  url="$(printf '%s\n' "$pinned" | sed -n '1p')"
  sha="${ORT_SHA256:-$(printf '%s\n' "$pinned" | sed -n '2p')}"
  validate_sha256 "$sha" "onnxruntime $asset"

  if ! mkdir -p -- "$LIB_DIR"; then
    fail "could not create library directory: $LIB_DIR"
  fi
  if ! ORT_TMP="$(mktemp -d -- "${TMPDIR:-/tmp}/fetch-models.XXXXXX")"; then
    fail "onnxruntime: could not create a temporary directory"
  fi
  tmp="$ORT_TMP"
  info "onnxruntime ${ORT_VERSION}: downloading $asset"
  if ! curl_fetch "$url" "$tmp/$asset"; then
    fail "onnxruntime: download failed: $url"
  fi
  if ! check_hash "$tmp/$asset" "$sha" "onnxruntime ${ORT_VERSION} ($asset)"; then
    report_mismatch "onnxruntime ${ORT_VERSION} ($url)" "$sha" "$HASH"
    exit 1
  fi
  info "onnxruntime ${ORT_VERSION}: sha256 verified ($asset)"
  info "onnxruntime ${ORT_VERSION}: extracting $asset"
  mkdir -p "$tmp/extract"
  if ! python3 - "$tmp/$asset" "$tmp/extract" <<'PY'
import os
import sys
import zipfile

wheel, output = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(wheel) as archive:
    for name in archive.namelist():
        if not name.startswith("onnxruntime/capi/libonnxruntime"):
            continue
        target = os.path.join(output, os.path.basename(name))
        with archive.open(name) as source, open(target, "wb") as destination:
            destination.write(source.read())
        os.chmod(target, 0o755)
PY
  then
    fail "onnxruntime: could not extract $asset"
  fi
  src="$tmp/extract"
  case "$libname" in
    libonnxruntime.dylib) versioned="libonnxruntime.${ORT_VERSION}.dylib" ;;
    libonnxruntime.so) versioned="libonnxruntime.so.${ORT_VERSION}" ;;
  esac
  if [ ! -f "$src/$versioned" ]; then
    fail "onnxruntime: wheel did not contain $versioned"
  fi
  if ! ln -sf "$versioned" "$src/$libname"; then
    fail "onnxruntime: could not link $libname"
  fi

  # Stage inside $LIB_DIR so each install is a same-filesystem rename, never a delete-then-copy.
  if ! ORT_STAGE="$(mktemp -d -- "$LIB_DIR/.ort-stage.XXXXXX")"; then
    fail "onnxruntime: could not create a staging directory in $LIB_DIR"
  fi
  stage="$ORT_STAGE"
  for entry in "$src"/libonnxruntime*; do
    if [ ! -f "$entry" ] && [ ! -L "$entry" ]; then
      continue
    fi
    cp -P -- "$entry" "$stage"/ ||
      fail "onnxruntime: could not stage $entry"
  done
  if [ ! -e "$stage/$libname" ]; then
    fail "onnxruntime: wheel did not contain $libname"
  fi
  chmod 755 "$stage"/libonnxruntime* ||
    fail "onnxruntime: could not mark the library executable"
  for entry in "$stage"/libonnxruntime*; do
    if [ ! -f "$entry" ] && [ ! -L "$entry" ]; then
      continue
    fi
    mv -f -- "$entry" "$LIB_DIR"/ ||
      fail "onnxruntime: could not install $entry"
  done
  if [ ! -f "$target" ] && [ ! -L "$target" ]; then
    fail "onnxruntime: $target is missing after install"
  fi
  rm -rf -- "$tmp"
  ORT_TMP=""
  rm -rf -- "$stage"
  ORT_STAGE=""
  info "onnxruntime ${ORT_VERSION}: installed $target"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --manifest)
      if [ $# -lt 2 ] || [ -z "$2" ]; then
        printf 'fetch-models: error: --manifest requires a value\n' >&2
        exit 2
      fi
      MANIFEST="$2"
      shift 2
      ;;
    --dir)
      if [ $# -lt 2 ] || [ -z "$2" ]; then
        printf 'fetch-models: error: --dir requires a value\n' >&2
        exit 2
      fi
      MODELS_DIR_ARG="$2"
      shift 2
      ;;
    --profile)
      if [ $# -lt 2 ] || [ -z "$2" ]; then
        printf 'fetch-models: error: --profile requires a value\n' >&2
        exit 2
      fi
      PROFILE="$2"
      shift 2
      ;;
    --ort-version)
      if [ $# -lt 2 ] || [ -z "$2" ]; then
        printf 'fetch-models: error: --ort-version requires a value\n' >&2
        exit 2
      fi
      ORT_VERSION="$2"
      shift 2
      ;;
    --ort-sha256)
      if [ $# -lt 2 ] || [ -z "$2" ]; then
        printf 'fetch-models: error: --ort-sha256 requires a value\n' >&2
        exit 2
      fi
      ORT_SHA256="$2"
      shift 2
      ;;
    --force)
      FORCE=1
      shift
      ;;
    --ort-only)
      ORT_ONLY=1
      shift
      ;;
    --help | -h)
      usage
      exit 0
      ;;
    -*)
      printf 'fetch-models: error: unknown option: %s\n' "$1" >&2
      usage >&2
      exit 2
      ;;
    *)
      printf 'fetch-models: error: unexpected argument: %s\n' "$1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

case "$ORT_VERSION" in
  "" | *[!0-9.]* | [!0-9]*)
    printf 'fetch-models: error: invalid --ort-version: %s (expected digits and dots, e.g. 1.32.0)\n' "$ORT_VERSION" >&2
    exit 2
    ;;
esac

if [ -n "$ORT_SHA256" ]; then
  case "$ORT_SHA256" in
    *[!0-9a-fA-F]*)
      printf 'fetch-models: error: invalid --ort-sha256: %s (expected 64 hex characters)\n' "$ORT_SHA256" >&2
      exit 2
      ;;
  esac
  if [ "${#ORT_SHA256}" -ne 64 ]; then
    printf 'fetch-models: error: invalid --ort-sha256: %s (expected 64 hex characters, got %d)\n' "$ORT_SHA256" "${#ORT_SHA256}" >&2
    exit 2
  fi
fi

if [ -n "$MODELS_DIR_ARG" ]; then
  DIR="$MODELS_DIR_ARG"
elif [ -n "${MODELS_DIR:-}" ]; then
  DIR="$MODELS_DIR"
else
  DIR="./assets/models"
fi

if [ "${FETCH_MODELS_ALLOW_LOCAL_URLS:-}" = "1" ]; then
  info "local URL allowlist active (test-only): file:// and http:// model URLs are accepted"
fi

if [ "$ORT_ONLY" -eq 1 ]; then
  fetch_ort
else
  fetch_models
fi
