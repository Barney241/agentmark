package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/guide"
)

const startHereFile = "START_HERE.md"

type guideTask struct {
	folder  string
	title   string
	tier    string
	minutes int
}

func (t guideTask) detail() string {
	var parts []string
	if t.tier != "" {
		parts = append(parts, t.tier)
	}
	if t.minutes > 0 {
		parts = append(parts, fmt.Sprintf("%d min", t.minutes))
	}
	if len(parts) == 0 {
		return t.title
	}
	return t.title + " (" + strings.Join(parts, ", ") + ")"
}

type startGuide struct {
	sessionDir string
	code       string
	tasks      []guideTask
	deadline   time.Time
	clockLine  string
	reportURL  string
}

func newStartGuide(local time.Time, result client.StartResult, sessionDir string) startGuide {
	g := startGuide{
		sessionDir: sessionDir,
		code:       result.Session.Code,
		deadline:   serverClock(local, result.ServerNow, result.Run.Deadline),
		clockLine:  deadlineLine(local, result),
		reportURL:  result.Run.ReportURL,
	}
	for _, task := range result.Tasks {
		g.tasks = append(g.tasks, guideTask{folder: client.TaskDirName(task.Position, task.TaskID), title: task.Title, tier: task.Tier, minutes: task.Minutes})
	}
	return g
}

func (g startGuide) work() []string { return plainLines(g.code, guide.Work()) }

func (g startGuide) handin() []string { return plainLines(g.code, guide.Handin()) }

func plainLines(code string, texts []string) []string {
	lines := make([]string, 0, len(texts))
	for _, text := range texts {
		lines = append(lines, guide.WithCode(text, code))
	}
	return lines
}

func (g startGuide) terminal() string {
	var b strings.Builder
	fmt.Fprintln(&b, "\nWhat to do now")
	fmt.Fprintf(&b, "  1. cd %s\n", g.sessionDir)
	fmt.Fprintln(&b, "     Your tasks, one folder each:")
	for _, task := range g.tasks {
		fmt.Fprintf(&b, "       %s  %s\n", task.folder, task.detail())
	}
	fmt.Fprintln(&b, "  2. Work on one task at a time:")
	for _, line := range g.work() {
		fmt.Fprintln(&b, "     "+line)
	}
	fmt.Fprintln(&b, "  3. Hand in each task:")
	for _, line := range g.handin() {
		fmt.Fprintln(&b, "     "+line)
	}
	fmt.Fprintln(&b, "  4. "+g.clockLine)
	if g.reportURL != "" {
		fmt.Fprintf(&b, "Your report: %s\n", g.reportURL)
	}
	fmt.Fprintf(&b, "This guide is saved in %s.\n", filepath.Join(g.sessionDir, startHereFile))
	return b.String()
}

func (g startGuide) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# What to do now\n\nSession %s. This folder: %s\n\n## Your tasks\n\n", g.code, g.sessionDir)
	for _, task := range g.tasks {
		fmt.Fprintf(&b, "- `%s`: %s\n", task.folder, task.detail())
	}
	fmt.Fprintln(&b, "\n## Work on one task at a time")
	fmt.Fprintln(&b)
	for _, line := range g.work() {
		fmt.Fprintln(&b, "- "+line)
	}
	fmt.Fprintln(&b, "\n## Hand in each task")
	fmt.Fprintln(&b)
	for _, line := range g.handin() {
		fmt.Fprintln(&b, "- "+line)
	}
	fmt.Fprintln(&b, "\n## Time and report")
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "- Deadline: %s local time. `agentmark status` shows the time left.\n", g.deadline.Format("Mon 2 Jan 15:04"))
	if g.reportURL != "" {
		fmt.Fprintf(&b, "- Your report: %s\n", g.reportURL)
	}
	return b.String()
}

func (g startGuide) save() error {
	return os.WriteFile(filepath.Join(g.sessionDir, startHereFile), []byte(g.markdown()), 0o644)
}
