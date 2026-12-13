#!/usr/bin/env bash
# Test retries and stamp handling with a fake Go executable (no network).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
temporary="$(mktemp -d)"
trap 'rm -rf "${temporary}"' EXIT
mkdir -p "${temporary}/scripts" "${temporary}/tools" "${temporary}/mock"
cp "${ROOT}/scripts/manage-go-tools.sh" "${temporary}/scripts/"
printf 'fixture\texample.com/fixture\texample.com/fixture\tv1.0.0\n' >"${temporary}/tools/go-tools.tsv"
export TOOLS_BIN="${temporary}/bin"
export GO_TEST_COUNT="${temporary}/count"
export GO_TEST_FAILURES=2

cat >"${temporary}/mock/go" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
if [[ "$1" == version ]]; then
	echo 'go version go1.27.5 linux/amd64'
	exit 0
fi
count="$(cat "${GO_TEST_COUNT}")"
count=$((count + 1))
printf '%s\n' "${count}" >"${GO_TEST_COUNT}"
if (( count <= GO_TEST_FAILURES )); then
	echo 'simulated network error' >&2
	exit 1
fi
case "$1" in
	install)
		printf '#!/usr/bin/env bash\nexit 0\n' >"${GOBIN}/fixture"
		chmod +x "${GOBIN}/fixture"
		;;
	list)
		printf '{"Version":"v1.1.0"}\n'
		;;
	*) exit 2 ;;
esac
MOCK
printf '#!/usr/bin/env bash\nexit 0\n' >"${temporary}/mock/sleep"
chmod +x "${temporary}/mock/"*
export PATH="${temporary}/mock:${PATH}"
manager="${temporary}/scripts/manage-go-tools.sh"

echo 0 >"${GO_TEST_COUNT}"
bash "${manager}" install fixture
test "$(cat "${GO_TEST_COUNT}")" -eq 3
test -x "${TOOLS_BIN}/fixture"
test -f "${TOOLS_BIN}/.stamps/fixture"
bash "${manager}" install fixture
test "$(cat "${GO_TEST_COUNT}")" -eq 3

echo 0 >"${GO_TEST_COUNT}"
bash "${manager}" update
test "$(cat "${GO_TEST_COUNT}")" -eq 3
test "$(cut -f 4 "${temporary}/tools/go-tools.tsv")" = v1.1.0

echo 0 >"${GO_TEST_COUNT}"
export GO_TEST_FAILURES=99
if bash "${manager}" install fixture; then
	echo 'Expected installation failure after three attempts' >&2
	exit 1
fi
test "$(cat "${GO_TEST_COUNT}")" -eq 3
grep -q 'v1.0.0' "${TOOLS_BIN}/.stamps/fixture"
echo 'Go tool retry tests passed.'
