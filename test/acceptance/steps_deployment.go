package acceptance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/core"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/taskreg"
)

func (w *world) registerDeployment(sc *godog.ScenarioContext) {
	sc.Step(`^"secrets/anthropic_api_key" and "secrets/admin_secret" exist and AGENTMARK_PUBLIC_URL is set$`, w.composeWithSecrets)
	sc.Step(`^I run "docker compose up -d"$`, w.composeUp)
	sc.Step(`^agentmarkd listens on 8090, migrations have run, model prices are seeded and tasks are synced$`, w.composeServing)
	sc.Step(`^GET "([^"]*)" returns the server version$`, w.composeVersion)

	sc.Step(`^the socket is not mounted$`, w.noDockerSocket)
	sc.Step(`^agentmarkd starts, logs "([^"]*)", and tests stages stay pending$`, w.startsWithoutDocker)

	sc.Step(`^AGENTMARK_PUBLIC_URL is unset$`, w.unsetPublicURL)
	sc.Step(`^agentmarkd refuses to start with "([^"]*)"$`, w.refusesToStart)

	sc.Step(`^agentmarkd embeds PocketBase, the API, worker, grader, judge, mock MCP, canary and the static web$`, pendingUntil("T2-T7 fill the embedded packages"))

	sc.Step(`^the image is built with "--build-arg VERSION=([^"]*)"$`, w.buildImage)
	sc.Step(`^"agentmarkd --version" prints "([^"]*)"$`, w.imageVersion)
	sc.Step(`^"/pb_data" exists owned by the agentmark user before VOLUME is declared, so a fresh named volume is writable$`, w.dataVolumeWritable)

	sc.Step(`^"\./agentmark-tasks" is a clone of the private repo github\.com/Barney241/agentmark-tasks$`, w.composeWithPack)
	sc.Step(`^compose mounts it at "/tasks" read-only and AGENTMARK_TASKS_DIR "/tasks" loads its tasks$`, w.composeLoadsPack)
	sc.Step(`^"\./agentmark-tasks" does not exist$`, w.composeWithoutPack)
	sc.Step(`^agentmarkd starts with only the example task and logs "([^"]*)"$`, w.composeExamplesOnly)
}

func (w *world) composeWithSecrets() error {
	project, err := w.newCompose()
	if err != nil {
		return err
	}
	for name, value := range map[string]string{"anthropic_api_key": "sk-ant-acceptance-placeholder", "admin_secret": "acceptance-admin-secret-0123456789"} {
		if err := os.WriteFile(filepath.Join(project.secretsDir, name), []byte(value+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) composeUp() error {
	if w.compose == nil {
		return errors.New("no compose project prepared")
	}
	return w.compose.up()
}

func (w *world) composeServing() error {
	if code, body, err := w.compose.get("/api/health"); err != nil || code != http.StatusOK {
		return fmt.Errorf("health: %d %s %v", code, body, err)
	}
	if code, body, err := w.compose.get("/api/am/tasks"); err != nil || code != http.StatusOK {
		return fmt.Errorf("tasks: %d %s %v", code, body, err)
	}
	logs, err := w.compose.logs()
	if err != nil {
		return err
	}
	for _, line := range []string{"tasks synced", "admin enabled", "judge enabled"} {
		if !strings.Contains(logs, line) {
			return fmt.Errorf("logs lack %q:\n%s", line, logs)
		}
	}
	return fmt.Errorf("%w: model prices are seeded by T2", godog.ErrPending)
}

func (w *world) composeVersion(path string) error {
	code, body, err := w.compose.get(path)
	if err != nil || code != http.StatusOK {
		return fmt.Errorf("%s: %d %s %v", path, code, body, err)
	}
	var version struct {
		Server string `json:"server"`
	}
	if err := json.Unmarshal(body, &version); err != nil {
		return err
	}
	if version.Server != w.compose.version {
		return fmt.Errorf("server = %q, want %q", version.Server, w.compose.version)
	}
	return nil
}

func (w *world) noDockerSocket() error {
	w.env["DOCKER_HOST"] = "unix://" + filepath.Join(w.root, "missing-docker.sock")
	return nil
}

func (w *world) startsWithoutDocker(line string) error {
	var out bytes.Buffer
	restore := logx.SetOutput(&out)
	defer restore()
	if err := w.boot(); err != nil {
		return err
	}
	if rec := w.app.Do(http.MethodGet, "/api/health", "", nil); rec.Code != http.StatusOK {
		return fmt.Errorf("health = %d", rec.Code)
	}
	if line != core.GradingDisabledLine || !strings.Contains(out.String(), line) {
		return fmt.Errorf("logs lack %q:\n%s", line, out.String())
	}
	return fmt.Errorf("%w: T4 keeps tests stages pending without docker", godog.ErrPending)
}

func (w *world) unsetPublicURL() error {
	delete(w.env, "AGENTMARK_PUBLIC_URL")
	return nil
}

func (w *world) refusesToStart(message string) error {
	_, err := core.NewServer("acceptance", func(key string) string { return w.env[key] }, []string{"serve", "--dir", w.dataDir})
	if err == nil || !strings.Contains(err.Error(), message) {
		return fmt.Errorf("NewServer error = %v, want %q", err, message)
	}
	return nil
}

func (w *world) buildImage(version string) error {
	if err := requireDocker(); err != nil {
		return err
	}
	_, err := docker("build", "-q", "--build-arg", "VERSION="+version, "-t", acceptanceImage, ".")
	return err
}

func (w *world) imageVersion(want string) error {
	out, err := docker("run", "--rm", "--entrypoint", "agentmarkd", acceptanceImage, "--version")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != want {
		return fmt.Errorf("agentmarkd --version = %q, want %q", strings.TrimSpace(out), want)
	}
	return nil
}

func (w *world) dataVolumeWritable() error {
	raw, err := os.ReadFile(filepath.Join(packtest.RepoRoot(), "Dockerfile"))
	if err != nil {
		return err
	}
	dockerfile := string(raw)
	chown, volume := strings.Index(dockerfile, "chown agentmark:agentmark /pb_data"), strings.Index(dockerfile, "VOLUME")
	if chown < 0 || volume < 0 || chown > volume {
		return errors.New("Dockerfile must chown /pb_data before declaring VOLUME")
	}
	volumeName := fmt.Sprintf("agentmark-acceptance-%d", os.Getpid())
	defer docker("volume", "rm", "-f", volumeName)
	out, err := docker("run", "--rm", "-v", volumeName+":/pb_data", "--entrypoint", "sh", acceptanceImage,
		"-c", "id -un && stat -c %U /pb_data && touch /pb_data/probe && echo writable")
	if err != nil {
		return err
	}
	if fields := strings.Fields(out); len(fields) != 3 || fields[0] != "agentmark" || fields[1] != "agentmark" || fields[2] != "writable" {
		return fmt.Errorf("volume probe = %q", out)
	}
	return nil
}

func (w *world) composeWithPack() error {
	if _, err := w.newCompose(); err != nil {
		return err
	}
	return w.gitCheckout("")
}

func (w *world) composeLoadsPack() error {
	mounts, err := w.compose.containerMounts()
	if err != nil {
		return err
	}
	mounted := false
	for _, mount := range mounts {
		if mount.Destination == "/tasks" {
			if mount.RW {
				return errors.New("/tasks is mounted read-write")
			}
			mounted = true
		}
	}
	if !mounted {
		return fmt.Errorf("no /tasks mount in %+v", mounts)
	}
	logs, err := w.compose.logs()
	if err != nil {
		return err
	}
	if strings.Contains(logs, taskreg.NoPackLogLine) || !strings.Contains(logs, "pack=agentmark-tasks@"+w.packCommit) {
		return fmt.Errorf("pack not loaded from /tasks:\n%s", logs)
	}
	return nil
}

func (w *world) composeWithoutPack() error {
	_, err := w.newCompose()
	return err
}

func (w *world) composeExamplesOnly(line string) error {
	code, body, err := w.compose.get("/api/am/tasks")
	if err != nil || code != http.StatusOK {
		return fmt.Errorf("tasks: %d %s %v", code, body, err)
	}
	var tasks []struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(body, &tasks); err != nil {
		return fmt.Errorf("tasks body %s: %w", body, err)
	}
	if len(tasks) != 1 || tasks[0].TaskID != packtest.ExampleTaskID {
		return fmt.Errorf("public tasks = %s", body)
	}
	logs, err := w.compose.logs()
	if err != nil {
		return err
	}
	if !strings.Contains(logs, line) {
		return fmt.Errorf("logs lack %q:\n%s", line, logs)
	}
	return nil
}
