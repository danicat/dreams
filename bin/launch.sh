#!/usr/bin/env bash
# Copyright 2026 Daniela Petruzalek
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PLUGIN_ROOT="${DREAMS_PLUGIN_ROOT:-$(cd "${SCRIPT_DIR}/.." && pwd)}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
RAW_ARCH="$(uname -m)"
case "${RAW_ARCH}" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) ARCH="${RAW_ARCH}" ;;
esac

CANDIDATE_PLATFORM="${PLUGIN_ROOT}/bin/dreams-${OS}-${ARCH}"
CANDIDATE_LOCAL="${PLUGIN_ROOT}/bin/dreams"

if [ -x "${CANDIDATE_PLATFORM}" ]; then
  exec "${CANDIDATE_PLATFORM}" "$@"
fi

if [ -x "${CANDIDATE_LOCAL}" ]; then
  exec "${CANDIDATE_LOCAL}" "$@"
fi

if PATH_BIN="$(command -v dreams 2>/dev/null || true)" && [ -n "${PATH_BIN}" ]; then
  exec "${PATH_BIN}" "$@"
fi

cat >&2 <<EOF
Dreams binary not found.
Checked:
  - ${CANDIDATE_PLATFORM}
  - ${CANDIDATE_LOCAL}
  - dreams on PATH

Install the Dreams Go binary with:
  go install github.com/danicat/dreams/cmd/dreams@latest
Or build it into the plugin directory:
  go build -o "${CANDIDATE_LOCAL}" ./cmd/dreams
EOF
exit 1
