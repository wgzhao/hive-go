package main

import (
	"fmt"
	"os"
	"strings"

	hive "github.com/wgzhao/hive-go"
	"golang.org/x/term"
)

// queryReporter renders server-side operation logs and live progress updates
// to stderr while keeping stdout strictly reserved for result data.
type queryReporter struct {
	out            *os.File
	tty            bool
	showLogs       bool
	showProgress   bool
	progressActive bool
}

func newQueryReporter(out *os.File, showLogs, showProgress bool) *queryReporter {
	return &queryReporter{
		out:          out,
		tty:          isTerminal(out),
		showLogs:     showLogs,
		showProgress: showProgress,
	}
}

func (r *queryReporter) attach(client *hive.Client) {
	if r.showLogs {
		client.SetOperationLogFunc(r.onLogs)
	} else {
		client.SetOperationLogFunc(nil)
	}
	if r.showProgress {
		client.SetProgressFunc(r.onProgress)
	} else {
		client.SetProgressFunc(nil)
	}
}

func (r *queryReporter) detach(client *hive.Client) {
	client.SetOperationLogFunc(nil)
	client.SetProgressFunc(nil)
	r.clearProgress()
}

func (r *queryReporter) clearProgress() {
	if r.progressActive && r.tty {
		fmt.Fprint(r.out, "\r\x1b[K")
		r.progressActive = false
	}
}

func (r *queryReporter) onLogs(lines []string) {
	r.clearProgress()
	for _, line := range lines {
		fmt.Fprintln(r.out, line)
	}
}

func (r *queryReporter) onProgress(u hive.ProgressUpdate) {
	line := formatProgressLine(u)
	if line == "" {
		return
	}
	if r.tty {
		if width, _, err := term.GetSize(int(r.out.Fd())); err == nil && width > 4 {
			if displayWidth(line) >= width {
				line = truncateDisplay(line, width-1)
			}
		}
		fmt.Fprintf(r.out, "\r\x1b[K%s", line)
		r.progressActive = true
		return
	}
	fmt.Fprintln(r.out, line)
}

func formatProgressLine(u hive.ProgressUpdate) string {
	pct := u.Percentage
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}

	const barWidth = 20
	filled := int(pct / 100 * barWidth)
	if filled > barWidth {
		filled = barWidth
	}
	bar := strings.Repeat("=", filled) + strings.Repeat(" ", barWidth-filled)

	summary := strings.TrimSpace(u.FooterSummary)
	if summary == "" && len(u.Rows) > 0 {
		parts := make([]string, 0, len(u.Rows))
		for _, row := range u.Rows {
			if len(row) == 0 {
				continue
			}
			parts = append(parts, strings.Join(row, " "))
		}
		summary = strings.Join(parts, " | ")
	}
	if summary == "" {
		return fmt.Sprintf("Progress: [%s] %5.1f%% (%s)", bar, pct, u.Status)
	}
	return fmt.Sprintf("Progress: [%s] %5.1f%% %s", bar, pct, summary)
}
