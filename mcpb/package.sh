#!/usr/bin/env bash
# Run from the repository root with a release tag and the GoReleaser download directory.
set -euo pipefail
export LC_ALL=C TZ=UTC
tag=${1:?expected release tag}
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo 'Expected vMAJOR.MINOR.PATCH' >&2; exit 1; }
version=${tag#v}
assets=$(realpath "${2:?expected release directory}")
mkdir -p dist
stage=$(mktemp -d dist/bundle.XXXXXX)
trap 'rm -rf "$stage"' EXIT
mkdir "$stage/bin"
cp mcpb/launch.cjs LICENSE "$stage/"
for os in linux darwin windows; do
  for arch in amd64 arm64; do
    target=${os}_${arch}
    ext=tar.gz
    if [[ $os == windows ]]; then ext=zip; fi
    archive=huragok_${version}_${target}.${ext}
    (cd "$assets" && awk -v file="$archive" '$2 == file' checksums.txt | sha256sum -c -)
    if [[ $os == windows ]]; then
      unzip -p "$assets/$archive" huragok.exe > "$stage/bin/$target.exe"
    else
      tar -xOzf "$assets/$archive" huragok > "$stage/bin/$target"
      chmod 755 "$stage/bin/$target"
    fi
  done
done

jq -n --arg version "$version" '
  {
    HURAGOK_FAL_KEY: "fal.ai API key for fal models",
    HURAGOK_MESHY_KEY: "Meshy API key",
    HURAGOK_TRIPO_KEY: "Tripo API key",
    HURAGOK_RODIN_KEY: "Rodin API key",
    HURAGOK_HUNYUAN_SECRET_ID: "Tencent Cloud SecretId for Hunyuan3D",
    HURAGOK_HUNYUAN_SECRET_KEY: "Tencent Cloud SecretKey for Hunyuan3D",
    HURAGOK_OPENAI_KEY: "OpenAI API key for concept images"
  } as $keys | {
    manifest_version: "0.3", name: "huragok", display_name: "Huragok", version: $version,
    description: "Compare 3D models from paid APIs side by side and optimize GLB meshes and textures locally.",
    author: {name: "jorgoose"}, license: "MIT",
    homepage: "https://github.com/jorgoose/huragok",
    server: {type: "node", entry_point: "launch.cjs", mcp_config: {
      command: "node", args: ["${__dirname}/launch.cjs"],
      env: ($keys | with_entries(.value = "${user_config.\(.key)}"))
    }},
    user_config: ($keys | map_values({type: "string", title: ., description: ., sensitive: true, required: false})),
    compatibility: {platforms: ["darwin", "linux", "win32"], runtimes: {node: ">=18"}}
  }' > "$stage/manifest.json"

# Keep the download hash stable across retries of the same release.
(cd "$stage" && touch -t 200001010000 manifest.json LICENSE launch.cjs bin/* && zip -qX bundle.zip manifest.json LICENSE launch.cjs bin/*)
mv "$stage/bundle.zip" dist/huragok.mcpb
jq --arg hash "$(sha256sum dist/huragok.mcpb | cut -d' ' -f1)" '{
  "$schema": "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
  name: "io.github.jorgoose/huragok", title: .display_name, description, version,
  repository: {url: .homepage, source: "github"},
  packages: [{registryType: "mcpb", fileSha256: $hash,
    identifier: "\(.homepage)/releases/download/v\(.version)/huragok.mcpb",
    transport: {type: "stdio"},
    environmentVariables: (.user_config | to_entries | map({name: .key, description: .value.description, isSecret: true, isRequired: false, format: "string"}))
  }]
}' "$stage/manifest.json" > dist/server.json
