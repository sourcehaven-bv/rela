package httpapi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// runScript runs script through runCommand and returns its messages. It
// fails the test when the run hangs, which a cancelled context does not end.
func runScript(t *testing.T, script string) (msgs []CommandMessage, ok bool) {
	t.Helper()
	app := newHandlerTestApp(t)
	bindRepo(app, t.TempDir())
	type result struct {
		msgs []CommandMessage
		ok   bool
	}
	done := make(chan result, 1)
	go func() {
		var res result
		res.ok = app.commands.runCommand(context.Background(), commandRun{
			cmd: CommandConfig{Script: script}, commandID: "c", input: &commandInput{}, execID: t.Name(), runKey: "run",
		}, func(msg CommandMessage) { res.msgs = append(res.msgs, msg) })
		done <- res
	}()
	select {
	case res := <-done:
		return res.msgs, res.ok
	case <-time.After(30 * time.Second):
		t.Fatal("the command hung")
		return nil, false
	}
}

// A failing command reports the end of a long stderr, marked as cut. This
// holds for many lines and for one line longer than any read buffer.
func TestRunCommand_StderrIsBounded(t *testing.T) {
	cases := map[string]string{
		"many lines": `yes 'a line of noise' | head -c 3000000 >&2; echo 'the real cause' >&2; exit 1`,
		"one line":   `head -c 3000000 /dev/zero | tr '\0' x >&2; echo 'the real cause' >&2; exit 1`,
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			msgs, ok := runScript(t, script)
			if ok || len(msgs) != 1 || msgs[0].Type != "error" {
				t.Fatalf("ok=%v, %d messages, want one error", ok, len(msgs))
			}
			text := msgs[0].Text
			if len(text) > commandErrorMaxBytes {
				t.Errorf("error text is %d bytes, want at most %d", len(text), commandErrorMaxBytes)
			}
			if !strings.HasPrefix(text, cutStartMark) || !strings.HasSuffix(text, "the real cause") {
				t.Errorf("error text = %.60q ... %q", text, text[max(0, len(text)-30):])
			}
		})
	}
}

// Short stderr is reported whole, and empty stderr gets a default text.
func TestRunCommand_ShortStderrIsWhole(t *testing.T) {
	for script, want := range map[string]string{
		`printf 'one\ntwo\n' >&2; exit 1`: "one\ntwo",
		`echo >&2; exit 1`:                "Command failed",
		`exit 1`:                          "Command failed",
	} {
		if msgs, ok := runScript(t, script); ok || len(msgs) != 1 || msgs[0].Text != want {
			t.Errorf("%s: ok=%v messages=%+v, want %q", script, ok, msgs, want)
		}
	}
}

// A stdout line over the limit is cut and marked, and the run goes on.
func TestRunCommand_LongStdoutLineIsCut(t *testing.T) {
	msgs, ok := runScript(t, `head -c 3000000 /dev/zero | tr '\0' x; echo; echo after; printf last`)
	if !ok || len(msgs) != 3 {
		t.Fatalf("ok=%v, %d messages, want success with 3", ok, len(msgs))
	}
	if n := len(msgs[0].Text); n > commandLineMaxBytes || !strings.HasSuffix(msgs[0].Text, cutEndMark) {
		t.Errorf("long line kept %d bytes, ends in %q", n, msgs[0].Text[n-20:])
	}
	if msgs[1].Text != "after" || msgs[2].Text != "last" {
		t.Errorf("lines after the long one = %q, %q", msgs[1].Text, msgs[2].Text)
	}
}

// A line of exactly the limit is whole, with either line ending, and one
// byte more is cut.
func TestReadLines_LimitIsExact(t *testing.T) {
	full := strings.Repeat("x", commandLineMaxBytes)
	var got []string
	readLines(strings.NewReader(full+"\n"+full+"\r\n"+full+"x\n"+full), func(l string) { got = append(got, l) })
	if len(got) != 4 || got[0] != full || got[1] != full || got[3] != full {
		t.Fatalf("a line of the limit was changed; %d lines", len(got))
	}
	if len(got[2]) != commandLineMaxBytes || !strings.HasSuffix(got[2], cutEndMark) {
		t.Errorf("a line over the limit kept %d bytes", len(got[2]))
	}
}

// One run gets a bounded number of download tokens, each with a bounded
// label; a file past the limit is still listed, without a token.
func TestMintFileToken_IsBounded(t *testing.T) {
	app := newHandlerTestApp(t)
	root := t.TempDir()
	bindRepo(app, root)
	if err := os.WriteFile(filepath.Join(root, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mint := func(run, label string) CommandMessage {
		return app.commands.mintFileToken(run, "c", CommandConfig{},
			CommandMessage{Type: "file", Path: "f", Label: label})
	}
	long := mint("run", strings.Repeat("x", 2*commandLabelMaxBytes))
	if entry, ok := app.commands.files.lookup(long.Token); !ok || len(entry.label) > commandLabelMaxBytes {
		t.Errorf("token found=%v with a label of %d bytes", ok, len(entry.label))
	}
	for i := 1; i < commandFilesPerRun; i++ {
		if mint("run", "f").Token == "" {
			t.Fatalf("file %d got no token", i)
		}
	}
	if msg := mint("run", "over"); msg.Token != "" || msg.Label != "over" {
		t.Errorf("file past the limit = %+v, want its label and no token", msg)
	}
	if mint("other", "f").Token == "" {
		t.Error("another run got no token")
	}
}

// A job keeps a bounded error text and marks a cut line.
func TestCommandJob_KeptTextIsBounded(t *testing.T) {
	j := testJob("a")
	j.add(CommandMessage{Type: "log", Text: strings.Repeat("é", jobMaxLineBytes)})
	j.add(CommandMessage{Type: "log", Text: "short"})
	j.add(CommandMessage{Type: "error", Text: strings.Repeat("é", commandErrorMaxBytes) + "cause"})
	v := j.view(0)
	if l := v.Lines[0]; len(l) > jobMaxLineBytes || !strings.HasSuffix(l, cutEndMark) || !utf8.ValidString(l) {
		t.Errorf("long line kept %d bytes, ends in %q", len(l), l[len(l)-20:])
	}
	if v.Lines[1] != "short" {
		t.Errorf("short line = %q", v.Lines[1])
	}
	if len(v.Error) > commandErrorMaxBytes || !strings.HasPrefix(v.Error, cutStartMark) ||
		!strings.HasSuffix(v.Error, "cause") || !utf8.ValidString(v.Error) {

		t.Errorf("error is %d bytes: %.60q", len(v.Error), v.Error)
	}
}
