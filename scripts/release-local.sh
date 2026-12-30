#!/bin/sh
# Copyright 2026 doguhanniltextra
# SPDX-License-Identifier: Apache-2.0

set -eu

version=${VERSION:-dev}
commit=${COMMIT:-unknown}
build_date=${BUILD_DATE:-unknown}
out=${OUT_DIR:-out/release}
mkdir -p "$out"
out=$(cd "$out" && pwd)

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
	goos=${target%/*}
	goarch=${target#*/}
	name="equilens_${version}_${goos}_${goarch}"
	bin="equilens"
	[ "$goos" = windows ] && bin="equilens.exe"
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT HUP INT TERM
	CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
		-ldflags="-s -w -X main.version=$version -X main.commit=$commit -X main.buildDate=$build_date" \
		-o "$tmp/$bin" ./cmd/equilens
	cp LICENSE NOTICE README.md "$tmp/"
	cp configs/server.example.yaml configs/server.api_key.example.yaml "$tmp/"
	if [ "$goos" = windows ]; then
		if command -v zip >/dev/null 2>&1; then
		(cd "$tmp" && zip -q -r "$out/$name.zip" "$bin" LICENSE NOTICE README.md server.example.yaml server.api_key.example.yaml)
		else
			echo "zip is required to package Windows releases" >&2
			exit 1
		fi
	else
		tar -czf "$out/$name.tar.gz" -C "$tmp" "$bin" LICENSE NOTICE README.md server.example.yaml server.api_key.example.yaml
	fi
	rm -rf "$tmp"
	trap - EXIT HUP INT TERM
done
if command -v sha256sum >/dev/null 2>&1; then
	(cd "$out" && sha256sum equilens_* > SHA256SUMS)
else
	(cd "$out" && shasum -a 256 equilens_* > SHA256SUMS)
fi
