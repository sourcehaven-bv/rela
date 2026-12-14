package httpapi

import (
	"bufio"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	// commandErrorMaxBytes is the most error text a run reports or a job
	// keeps. The end is kept, because the cause of a failure comes last.
	commandErrorMaxBytes = 64 << 10
	// commandLineMaxBytes is the most of one stdout line that is read.
	commandLineMaxBytes = 64 << 10
	// commandFilesPerRun and commandLabelMaxBytes cap the download tokens
	// of one run and the label each one holds.
	commandFilesPerRun   = 1000
	commandLabelMaxBytes = 4 << 10

	// cutStartMark and cutEndMark show that output was cut.
	cutStartMark = "[earlier output cut]\n"
	cutEndMark   = " [line cut]"
)

// tailBuffer keeps the end of what is written to it. It holds one byte more
// than commandErrorMaxBytes, so [tailBuffer.String] sees that text was cut.
type tailBuffer struct {
	buf []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - (commandErrorMaxBytes + 1); over > 0 {
		b.buf = append(b.buf[:0], b.buf[over:]...)
	}
	return len(p), nil
}

// String is the kept text without surrounding space, marked when cut.
func (b *tailBuffer) String() string {
	return strings.TrimSpace(keepEnd(string(b.buf), commandErrorMaxBytes))
}

// keepEnd cuts s to its last limit bytes, the mark included.
func keepEnd(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	from := len(s) - limit + len(cutStartMark)
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	return cutStartMark + s[from:]
}

// keepStart cuts s to its first limit bytes, the mark included.
func keepStart(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	to := limit - len(cutEndMark)
	for to > 0 && !utf8.RuneStart(s[to]) {
		to--
	}
	return s[:to] + cutEndMark
}

// readLines calls fn with each line of r until r ends. It cuts and marks a
// line over commandLineMaxBytes and reads past the rest of it, so the
// writer of r never blocks on a line that is too long.
func readLines(r io.Reader, fn func(line string)) {
	br := bufio.NewReaderSize(r, commandLineMaxBytes+len("\r\n"))
	for {
		raw, more, err := br.ReadLine()
		if err != nil {
			return
		}
		line := keepStart(string(raw), commandLineMaxBytes)
		for more && err == nil {
			_, more, err = br.ReadLine()
		}
		fn(line)
	}
}
