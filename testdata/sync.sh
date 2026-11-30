#!/usr/bin/env bash
# Refresh testdata/SPEC.md and the golden v0.3 bundles under testdata/v0.3/
# from the upstream Open Knowledge Format repository at a pinned commit.
#
# Usage:
#   ./testdata/sync.sh [commit]
#
# Defaults to the pinned commit SHA recorded in testdata/v0.3/ATTRIBUTION.

set -euo pipefail

REPO_URL="https://github.com/open-knowledge-format/open-knowledge-format.git"
COMMIT="${1:-527e81a}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
V03_DIR="${SCRIPT_DIR}/v0.3"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/okf-spec-sync.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

clone="${tmp}/spec"
git clone --quiet "$REPO_URL" "$clone"
git -C "$clone" checkout --quiet "$COMMIT"
short_sha="$(git -C "$clone" rev-parse --short=7 HEAD)"

cp "${clone}/SPEC.md" "${SCRIPT_DIR}/SPEC.md"
cp "${clone}/LICENSE.md" "${V03_DIR}/LICENSE.md"

bundle_names=()
for src in "${clone}/bundles"/*; do
	[ -d "$src" ] || continue
	name="$(basename "$src")"
	bundle_names+=("$name")
	rm -rf "${V03_DIR:?}/${name}"
	cp -R "$src" "${V03_DIR}/${name}"
done

bundle_list="$(printf '%s, ' "${bundle_names[@]}")"
bundle_list="${bundle_list%, }"

cat >"${V03_DIR}/ATTRIBUTION" <<EOF
The bundles in this directory (${bundle_list}) are copied unmodified from the bundles/ directory of the
Open Knowledge Format repository:

	https://github.com/open-knowledge-format/open-knowledge-format
	commit ${short_sha}

They are licensed under the Apache License, Version 2.0; see LICENSE.md
in this directory, copied from the same commit. ../SPEC.md is the OKF
v0.3 specification from the same commit.

The tests use them as golden OKF v0.3 bundles. To refresh:

	./testdata/sync.sh ${short_sha}
EOF

echo "Synced testdata/SPEC.md and testdata/v0.3/ from ${REPO_URL} @ ${short_sha}"
