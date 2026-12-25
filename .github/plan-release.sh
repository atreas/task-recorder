#!/usr/bin/env bash
# Says which version a push to main becomes, and what is new in it. Prints
# nothing if nothing has changed that people install.
#
# The version is the one at the top of CHANGELOG.md. If that is already
# released, it is the next patch, and the commits say what is new.
set -euo pipefail

last=$(git tag --list 'v[0-9]*' --sort=-version:refname | sed -n 1p)
last=${last#v}
if ! git merge-base --is-ancestor "v$last" HEAD; then
  echo "This commit is older than version $last. If an old run was started again, that is why." >&2
  exit 1
fi
shipped=(cmd internal window setup/TaskRecorder.iss 'setup/*.png' install.ps1 build.ps1 go.mod LICENSE
  ':!window/TaskRecorder.Tests' ':!*_test.go' ':!*/testdata/*')
if git diff --quiet "v$last" HEAD -- "${shipped[@]}"; then
  exit
fi

version=$(sed -n 's/^## \([0-9]*\.[0-9]*\.[0-9]*\),.*/\1/p' CHANGELOG.md | sed -n 1p)
newest=$(printf '%s\n' "$last" "$version" | sort -V | tail -n 1)
if [[ $version != "$last" && $version == "$newest" ]]; then
  notes=$(awk -v heading="## $version," 'index($0, "## ") == 1 { on = index($0, heading) == 1; next } on' CHANGELOG.md)
else
  version="${last%.*}.$((${last##*.} + 1))"
  notes=$(git log --no-merges --format='- %s' "v$last..HEAD" -- "${shipped[@]}")
fi
printf '%s\n%s\n' "$version" "$notes"
