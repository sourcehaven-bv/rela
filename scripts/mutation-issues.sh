#!/usr/bin/env bash
# Keep one GitHub issue per package in line with the reports of a mutation sweep.
#
# Usage: mutation-issues.sh <report-dir> <package>...
# Needs GH_TOKEN and RUN_URL. With - for / in the package name, reads
# <report-dir>/mutation-<package>/<package>.{json,md}. The reports come from a job
# that runs third-party code, so nothing in them is trusted as a command.
#
# clean      closes the open issue
# findings   creates or updates the issue; comments when the findings changed
# otherwise  leaves the issue alone and makes this script fail
#
# A failed lookup is an error, never "no issue": that would file a duplicate.
set -uo pipefail

dir=$1
shift
label=mutation-survivors
page_limit=200
failures=0

fail() {
  echo "ERROR: $*" >&2
  failures=$((failures + 1))
}

findings_hash() { sed -n 's/^<!-- findings:\([0-9a-f]*\) -->$/\1/p' | head -1; }

# Prints an untrusted report without control characters or live mentions, also
# those written as an HTML entity.
clean_text() {
  [ -f "$1" ] && [ ! -L "$1" ] || return 1
  LC_ALL=C tr -d '\000-\011\013-\037\177' <"$1" |
    LC_ALL=C sed -E -e 's/&(#|commat)/\&amp;\1/g' -e $'s/@/@\xe2\x80\x8b/g'
}

gh label create "$label" --description "Filed by the weekly mutation sweep" --color FBCA04 --force ||
  echo "WARNING: could not create the $label label, continuing"

if ! listing=$(gh issue list --label "$label" --state open --limit "$page_limit" --json number,title,body); then
  echo "ERROR: could not list the open issues" >&2
  exit 1
fi
if [ "$(jq length <<<"$listing")" -ge "$page_limit" ]; then
  echo "ERROR: $page_limit or more open $label issues, so a match could be missed" >&2
  exit 1
fi

for pkg in "$@"; do
  slug=${pkg//\//-}
  report="$dir/mutation-$slug/$slug"
  title="Mutation survivors: $pkg"
  outcome=$(jq -r .outcome "$report.json" 2>/dev/null) || outcome=missing
  case "$outcome" in clean | findings | no-verdict | missing) ;; *) outcome=invalid ;; esac
  existing=$(TITLE="$title" jq -r 'map(select(.title == env.TITLE)) | .[0].number // empty' <<<"$listing")
  echo "$pkg: $outcome${existing:+, open issue $existing}"

  case "$outcome" in
    clean)
      [ -z "$existing" ] ||
        gh issue close "$existing" --comment "The sweep found nothing new: $RUN_URL" ||
        fail "$pkg: could not close issue $existing"
      ;;
    findings)
      body=$(mktemp)
      { clean_text "$report.md" && printf '\nLast run: %s\n' "$RUN_URL"; } >"$body" || {
        fail "$pkg: no issue text"
        continue
      }
      if [ -z "$existing" ]; then
        gh issue create --title "$title" --label "$label" --body-file "$body" ||
          fail "$pkg: could not create the issue"
        continue
      fi
      old=$(TITLE="$title" jq -r 'map(select(.title == env.TITLE)) | .[0].body' <<<"$listing" | tr -d '\r' | findings_hash)
      # Comment first: the edit stores the new hash, after which a lost comment
      # would never be retried.
      [ "$old" = "$(findings_hash <"$body")" ] ||
        gh issue comment "$existing" --body "The findings changed: $RUN_URL" || {
        fail "$pkg: could not comment on issue $existing"
        continue
      }
      gh issue edit "$existing" --body-file "$body" || fail "$pkg: could not edit issue $existing"
      ;;
    *) fail "$pkg: the sweep gave no verdict ($outcome)" ;;
  esac
done

[ "$failures" -eq 0 ]
