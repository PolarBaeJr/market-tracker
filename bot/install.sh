#!/usr/bin/env bash
# fx-monitor installer for Raspberry Pi (or any Debian-ish Linux).
# Copies fx_check.py into ~/fx_monitor, runs a smoke test, and offers
# to add a crontab entry.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET_DIR="${HOME}/fx_monitor"
TARGET_SCRIPT="${TARGET_DIR}/fx_check.py"

echo "==> fx-monitor installer"
echo "    Target directory: ${TARGET_DIR}"

# Python version check
if ! command -v python3 >/dev/null 2>&1; then
    echo "ERROR: python3 not found in PATH" >&2
    exit 1
fi
PY_VERSION="$(python3 -c 'import sys; print(f"{sys.version_info.major}.{sys.version_info.minor}")')"
PY_MAJOR="$(echo "${PY_VERSION}" | cut -d. -f1)"
PY_MINOR="$(echo "${PY_VERSION}" | cut -d. -f2)"
if [[ "${PY_MAJOR}" -lt 3 ]] || { [[ "${PY_MAJOR}" -eq 3 ]] && [[ "${PY_MINOR}" -lt 10 ]]; }; then
    echo "ERROR: Python 3.10+ required (found ${PY_VERSION})" >&2
    exit 1
fi
echo "    Python: ${PY_VERSION} ok"

# Create target directory and copy script
mkdir -p "${TARGET_DIR}"
cp "${SCRIPT_DIR}/src/fx_check.py" "${TARGET_SCRIPT}"
chmod +x "${TARGET_SCRIPT}"
echo "    Installed: ${TARGET_SCRIPT}"

# Smoke test
echo ""
echo "==> Running smoke test..."
if python3 "${TARGET_SCRIPT}"; then
    echo ""
    echo "    Smoke test passed."
else
    echo ""
    echo "WARN: Smoke test failed. Check network connectivity and re-run." >&2
    echo "      Continuing with cron setup anyway." >&2
fi

# Optional: install cron entry
echo ""
read -r -p "==> Install cron entry to run daily at 9:00 AM? [y/N] " REPLY
if [[ "${REPLY}" =~ ^[Yy]$ ]]; then
    PYTHON_BIN="$(command -v python3)"
    CRON_LINE="0 9 * * * ${PYTHON_BIN} ${TARGET_SCRIPT} >> ${TARGET_DIR}/cron.log 2>&1"

    # Check if entry already exists
    if crontab -l 2>/dev/null | grep -qF "${TARGET_SCRIPT}"; then
        echo "    Cron entry for fx_check.py already exists. Skipping."
    else
        # Append to existing crontab (preserves other entries)
        ( crontab -l 2>/dev/null || true; echo "${CRON_LINE}" ) | crontab -
        echo "    Added: ${CRON_LINE}"
    fi
else
    echo "    Skipped cron setup. To add manually:"
    echo "      crontab -e"
    echo "    Then paste:"
    echo "      0 9 * * * $(command -v python3) ${TARGET_SCRIPT} >> ${TARGET_DIR}/cron.log 2>&1"
fi

echo ""
echo "==> Done."
echo "    Logs:      ${TARGET_DIR}/fx_check.log"
echo "    Snapshots: ${TARGET_DIR}/snapshots/"
echo "    Cron log:  ${TARGET_DIR}/cron.log"
echo ""
echo "    To add Discord notifications, edit ${TARGET_SCRIPT}"
echo "    and set DISCORD_WEBHOOK = \"https://discord.com/api/webhooks/...\""
