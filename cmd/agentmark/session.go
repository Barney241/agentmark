package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

var errRevoked = errors.New("device revoked; ask the organizer")

type prompter struct {
	reader *bufio.Reader
	out    io.Writer
}

func newPrompter(env *clicmd.Env) *prompter {
	return &prompter{reader: bufio.NewReader(env.Stdin), out: env.Stdout}
}

func (p *prompter) ask(question string) (string, error) {
	fmt.Fprint(p.out, question)
	line, err := p.reader.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		if errors.Is(err, io.EOF) {
			return "", errors.New("no input")
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *prompter) confirm(question string) (bool, error) {
	answer, err := p.ask(question)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), nil
}

func authedClient(env *clicmd.Env) (*client.Client, error) {
	if env.Config.DeviceToken == "" {
		return nil, client.ErrNotJoined
	}
	if env.Server == "" {
		return nil, errors.New("no server configured: pass --server URL")
	}
	return client.New(env.Server, env.Config.DeviceToken, env.Version), nil
}

func explain(err error) error {
	if client.Revoked(err) {
		return errRevoked
	}
	return err
}

func deviceName() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "device"
	}
	return name
}

func formatRemaining(d time.Duration) string {
	d = d.Round(time.Second)
	if d >= time.Hour {
		d = d.Round(time.Minute)
	}
	hours := int(d.Hours())
	minutes := int(d.Minutes()) % 60
	seconds := int(d.Seconds()) % 60
	if hours > 0 {
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	}
	return fmt.Sprintf("%dm%02ds", minutes, seconds)
}

func serverClock(local, serverNow, at time.Time) time.Time {
	return local.Add(at.Sub(serverNow))
}

func sentence(text string) string {
	if strings.HasSuffix(text, ".") {
		return text
	}
	return text + "."
}
