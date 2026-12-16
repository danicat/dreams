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
#
# Intentional Layer 1 credential helper for Dreams (${PLUGIN_DATA}/.env, mode 0600).
# Never accepts raw secrets on the command line; secrets are read only via silent
# interactive stdin (`--set-secret`) or edited directly in the 0600 .env file.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PLUGIN_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
DATA_DIR="${PLUGIN_DATA:-${HOME}/.gemini/antigravity/plugin_data/dreams}"
ENV_FILE="${DATA_DIR}/.env"

usage() {
  cat <<EOF
Usage: $(basename "$0") <command> [args]

Commands:
  --path                             Print the resolved .env file path
  --init                             Create a commented 0600 .env template if absent
  --enterprise <project> [location]  Configure Gemini Enterprise (Google Cloud ADC)
  --set-secret <VAR_NAME>            Prompt silently (read -rs) for a secret and save to .env
  --check                            Verify active credentials via 'dreams setup --check'
EOF
}

ensure_dir() {
  mkdir -p "${DATA_DIR}"
  chmod 700 "${DATA_DIR}"
}

write_template_if_missing() {
  ensure_dir
  if [ ! -f "${ENV_FILE}" ]; then
    umask 077
    cat > "${ENV_FILE}" <<'EOF'
# Dreams AI Configuration (Layer 1 · mode 0600)
# Uncomment ONE of the two provider options below, save, then run: dreams setup --check

# --- Option 1: Gemini Enterprise (Google Cloud ADC) ---
# Run 'gcloud auth application-default login' once in your terminal first.
# GOOGLE_GENAI_USE_ENTERPRISE=true
# GOOGLE_CLOUD_PROJECT=your-gcp-project-id
# GOOGLE_CLOUD_LOCATION=global

# --- Option 2: Gemini Developer API (Google AI Studio) ---
# Create a key at https://aistudio.google.com/apikey
# GOOGLE_GENAI_USE_ENTERPRISE=false
# GEMINI_API_KEY=your-api-key
EOF
    chmod 600 "${ENV_FILE}"
  fi
}

upsert_var() {
  local key="$1"
  local val="$2"
  ensure_dir
  local tmp="${ENV_FILE}.tmp.$$"
  umask 077
  if [ -f "${ENV_FILE}" ]; then
    grep -v -E "^[[:space:]]*(export[[:space:]]+)?${key}=" "${ENV_FILE}" > "${tmp}" || true
  else
    : > "${tmp}"
  fi
  printf '%s=%s\n' "${key}" "${val}" >> "${tmp}"
  chmod 600 "${tmp}"
  mv "${tmp}" "${ENV_FILE}"
}

case "${1:-}" in
  --path)
    printf '%s\n' "${ENV_FILE}"
    ;;
  --init)
    write_template_if_missing
    printf 'Initialized %s (mode 0600)\n' "${ENV_FILE}"
    ;;
  --enterprise)
    project="${2:-}"
    location="${3:-global}"
    if [ -z "${project}" ]; then
      echo "Error: Google Cloud Project ID is required: --enterprise <project> [location]" >&2
      exit 2
    fi
    ensure_dir
    umask 077
    tmp="${ENV_FILE}.tmp.$$"
    cat > "${tmp}" <<EOF
# Dreams AI Configuration (Gemini Enterprise · Google Cloud ADC)
GOOGLE_GENAI_USE_ENTERPRISE=true
GOOGLE_CLOUD_PROJECT=${project}
GOOGLE_CLOUD_LOCATION=${location}
EOF
    chmod 600 "${tmp}"
    mv "${tmp}" "${ENV_FILE}"
    printf 'Saved Gemini Enterprise configuration to %s (project=%s, location=%s)\n' "${ENV_FILE}" "${project}" "${location}"
    if [ ! -f "${HOME}/.config/gcloud/application_default_credentials.json" ] && [ -z "${GOOGLE_APPLICATION_CREDENTIALS:-}" ]; then
      echo "Note: Application Default Credentials not found yet. Run: gcloud auth application-default login"
    fi
    ;;
  --set-secret)
    var_name="${2:-}"
    if [ -z "${var_name}" ]; then
      echo "Error: variable name is required: --set-secret <VAR_NAME>" >&2
      exit 2
    fi
    if [ ! -t 0 ]; then
      echo "Error: --set-secret must be run interactively in your own terminal so secrets never pass through chat or command arguments." >&2
      exit 2
    fi
    printf 'Enter value for %s (input hidden): ' "${var_name}"
    IFS= read -rs secret_val
    printf '\n'
    if [ -z "${secret_val}" ]; then
      echo "Error: empty value rejected; ${ENV_FILE} unchanged." >&2
      exit 2
    fi
    write_template_if_missing
    if [ "${var_name}" = "GEMINI_API_KEY" ] || [ "${var_name}" = "GOOGLE_API_KEY" ]; then
      upsert_var "GOOGLE_GENAI_USE_ENTERPRISE" "false"
    fi
    upsert_var "${var_name}" "${secret_val}"
    unset secret_val
    printf 'Saved %s to %s (mode 0600)\n' "${var_name}" "${ENV_FILE}"
    ;;
  --check)
    exec bash "${PLUGIN_ROOT}/bin/launch.sh" setup --check
    ;;
  *)
    usage
    exit 2
    ;;
esac
