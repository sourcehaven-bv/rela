package mutsweep

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fakeGH = `#!/usr/bin/env bash
case "$1 $2" in
"issue list") [ -z "$FAIL_LIST" ] || exit 1; cat "$LISTING" ;;
*) [ "$1 $2" != "$FAIL_ON" ] || exit 1
  prev=; for arg; do [ "$prev" != --body-file ] || cp "$arg" "${COPY:-/dev/null}"; prev=$arg; done; echo "$*" | sed 's/ --body.*//; s/ --comment.*//' >> "$CALLS" ;;
esac
`

func TestMutationIssues_CleansTheReport(t *testing.T) {
	dir := t.TempDir()
	const hostile = "aa -->\n@one &#64;two &#x40;three &commat;four \x1b[31m\x01\r a && b\n<!-- "
	if _, err := runIssues(t, "findings", hostile, "[]", "COPY="+filepath.Join(dir, "body")); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "body"))
	if err != nil {
		t.Fatal(err)
	}
	want := "@\u200bone &amp;#64;two &amp;#x40;three &amp;commat;four [31m a && b\n"
	if !strings.Contains(string(body), want) {
		t.Errorf("want %q in %q", want, body)
	}
}

// runIssues runs scripts/mutation-issues.sh for one package against a fake gh
// and returns the gh calls that change something.
func runIssues(t *testing.T, outcome, hash, listing string, env ...string) (calls string, err error) {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, lookErr := exec.LookPath(tool); lookErr != nil {
			t.Skipf("needs %s", tool)
		}
	}
	dir := t.TempDir()
	put := func(name, text string, mode os.FileMode) {
		if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(text), mode); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	if mkErr := os.Mkdir(filepath.Join(dir, "mutation-internal-acl"), 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	put("gh", fakeGH, 0o700)
	put("listing", listing, 0o600)
	put("calls", "", 0o600)
	if outcome != "" {
		put("mutation-internal-acl/internal-acl.json", `{"outcome":"`+outcome+`"}`, 0o600)
		put("mutation-internal-acl/internal-acl.md", "<!-- findings:"+hash+" -->\ntext\n", 0o600)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "../../scripts/mutation-issues.sh", dir, testPkg)
	cmd.Env = append(os.Environ(), append(env, "PATH="+dir+":"+os.Getenv("PATH"), "RUN_URL=http://run",
		"LISTING="+filepath.Join(dir, "listing"), "CALLS="+filepath.Join(dir, "calls"))...)
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	data, readErr := os.ReadFile(filepath.Join(dir, "calls"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	var kept []string
	for line := range strings.Lines(string(data)) {
		if !strings.HasPrefix(line, "label ") {
			kept = append(kept, strings.TrimSpace(line))
		}
	}
	return strings.Join(kept, "; "), err
}

func TestMutationIssues(t *testing.T) {
	const (
		none  = `[]`
		other = `[{"number":3,"title":"Mutation survivors: internal/acl/sub","body":""}]`
		open  = `[{"number":7,"title":"Mutation survivors: internal/acl","body":"<!-- findings:aa -->\r\nold"}]`
	)
	for _, tc := range []struct {
		name, outcome, hash, listing string
		env                          []string
		want                         string
		wantErr                      bool
	}{
		{name: "new finding", outcome: "findings", hash: "aa", listing: none,
			want: "issue create --title Mutation survivors: internal/acl --label mutation-survivors"},
		{name: "similar title is another issue", outcome: "findings", hash: "aa", listing: other,
			want: "issue create --title Mutation survivors: internal/acl --label mutation-survivors"},
		{name: "same findings", outcome: "findings", hash: "aa", listing: open, want: "issue edit 7"},
		{name: "changed findings", outcome: "findings", hash: "bb", listing: open,
			want: "issue comment 7; issue edit 7"},
		{name: "clean closes", outcome: "clean", listing: open, want: "issue close 7"},
		{name: "clean without issue", outcome: "clean", listing: none},
		{name: "no verdict", outcome: "no-verdict", listing: open, wantErr: true},
		{name: "unknown outcome", outcome: "clean ", listing: open, wantErr: true},
		{name: "missing report", listing: open, wantErr: true},
		{name: "failed comment is retried", outcome: "findings", hash: "bb", listing: open,
			env: []string{"FAIL_ON=issue comment"}, wantErr: true},
		{name: "failed create", outcome: "findings", hash: "aa", listing: none,
			env: []string{"FAIL_ON=issue create"}, wantErr: true},
		{name: "failed close", outcome: "clean", listing: open,
			env: []string{"FAIL_ON=issue close"}, wantErr: true},
		{name: "failed lookup", outcome: "findings", hash: "aa", listing: none,
			env: []string{"FAIL_LIST=1"}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runIssues(t, tc.outcome, tc.hash, tc.listing, tc.env...)
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Errorf("got calls %q, error %v; want %q, error %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
