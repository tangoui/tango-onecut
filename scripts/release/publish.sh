#!/usr/bin/env bash
set -euo pipefail

scripts=$(cd "$(dirname "$0")" && pwd)
repo=${GITHUB_REPOSITORY:?repository}
tag=${1:?tag}
commit=${2:?commit SHA}
assets=${3:?asset directory}
prerelease=$(python3 "$scripts/version.py" prerelease "$tag")

check_tag() {
    local current
    current=$(gh api "repos/$repo/commits/$tag" --jq .sha)
    [[ $current == "$commit" ]] || {
        echo "Tag $tag no longer resolves to the built commit $commit" >&2
        exit 1
    }
}

check_tag
if ! release=$(gh release view "$tag" -R "$repo" --json databaseId,isDraft,isPrerelease); then
    options=()
    if [[ $prerelease == true ]]; then options+=(--prerelease); fi
    gh release create "$tag" -R "$repo" --verify-tag --draft --latest=false --generate-notes "${options[@]}"
    release=$(gh release view "$tag" -R "$repo" --json databaseId,isDraft,isPrerelease)
fi
id=$(jq -er .databaseId <<<"$release")
draft=$(jq -r .isDraft <<<"$release")
verify_assets() {
    gh api --paginate --slurp "repos/$repo/releases/$id/assets?per_page=100" |
        python3 "$scripts/collect.py" verify-remote "$assets"
}

if [[ $draft == false ]]; then
    [[ $(jq -r .isPrerelease <<<"$release") == "$prerelease" ]]
    verify_assets
    exit 0
fi

gh release upload "$tag" -R "$repo" --clobber "$assets"/*
verify_assets
check_tag
if [[ $prerelease == true ]]; then
    gh release edit "$tag" -R "$repo" --draft=false --prerelease --latest=false
else
    gh release edit "$tag" -R "$repo" --draft=false --prerelease=false --latest
fi
