#!/usr/bin/env bash
set -euo pipefail

app=${1:?Specify the app}
binary=${2:?Specify the binary}
dist="dist/$app"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export SYFT_CHECK_FOR_APP_UPDATE=false
epoch=$(git log -1 --format=%ct)

# Resolve each external base once. A later weekly refresh can use newer inputs.
declare -a contexts=()
if [[ ${CHECK_IMAGES:-false} == true ]]; then
	while read -r base; do
		digest=$(docker buildx imagetools inspect "$base" --format '{{.Manifest.Digest}}')
		[[ $digest =~ ^sha256:[0-9a-f]{64}$ ]] || exit 1
		echo "Base image $base@$digest"
		contexts+=(--build-context "$base=docker-image://$base@$digest")
	done < <(awk '/^FROM / && $NF != "scratch" {print ($2 ~ /^--platform=/ ? $3 : $2)}' \
		"apps/$app"/Dockerfile.goreleaser* | sort -u)
fi

build_images() {
	local context=$1 arch=$2 dockerfile image digest
	mkdir -p "$context/linux/$arch"
	cp "$dist"/"${app}_linux_${arch}"*/"$binary" "$context/linux/$arch/"
	cp LICENSE "$context/"
	for dockerfile in "apps/$app"/Dockerfile.goreleaser*; do
		image="$(basename "$dockerfile")-$arch"
		cp "$dockerfile" "$context/Dockerfile"
		# Compare the platform manifest. BuildKit adds per-run attestations to the index.
		docker buildx build --no-cache --platform "linux/$arch" --provenance=false --sbom=false \
			"${contexts[@]}" --build-arg "SOURCE_DATE_EPOCH=$epoch" \
			--output "type=oci,rewrite-timestamp=true,dest=$work/image.tar" \
			--metadata-file "$work/metadata.json" "$context"
		digest=$(jq -er '."containerimage.digest" | select(test("^sha256:[0-9a-f]{64}$"))' "$work/metadata.json")
		echo "$digest  $image" >>"$report"
		syft "oci-archive:$work/image.tar" --source-name "$image" -o "spdx-json=$work/$image.sbom.json"
		record_sbom "$work/$image.sbom.json"
	done
}

record_sbom() {
	local file=$1 checksum
	# Preserve the original SPDX report. Only the UUID and generation time vary.
	jq -eS '
		if .spdxVersion and .creationInfo.created and (.packages | length > 0) then
			del(.creationInfo.created) |
			.documentNamespace |= sub("[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$"; "")
		else error("Incomplete SPDX report") end
	' "$file" >"$work/normalized.json"
	checksum=$(sha256sum "$work/normalized.json")
	echo "${checksum%% *}  ${file##*/}" >>"$report"
}

for run in 1 2; do
	report="$work/$run"
	goreleaser release --snapshot --clean --skip=docker,sign,publish --config "apps/$app/.goreleaser.yml"
	grep -v '\.sbom\.json$' "$dist/checksums.txt" >"$report"
	for file in "$dist"/*.tar.gz "$dist"/*.zip; do
		[[ -f $file ]] || continue
		test -s "$file.sbom.json"
	done
	for sbom in "$dist"/*.sbom.json; do
		record_sbom "$sbom"
	done
	if [[ ${CHECK_IMAGES:-false} == true ]]; then
		build_images "$work/context-$run-amd64" amd64
		if compgen -G "$dist/${app}_linux_arm64*" >/dev/null; then
			build_images "$work/context-$run-arm64" arm64
		fi
	fi
done
diff -u "$work/1" "$work/2"
