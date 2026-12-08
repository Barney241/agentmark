package acceptance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/install"
)

const (
	installRunWait     = 3 * time.Minute
	namePrompt         = "Your name (shown on the leaderboard):"
	rosterName         = "Ada Lovelace"
	joinedLine         = "Joined"
	releasesPageURL    = "https://github.com/Barney241/agentmark/releases"
	joinPath           = "/api/am/join"
	startPath          = "/api/am/start"
	versionPath        = "/api/am/version"
	containerBinMarker = "installed-binary-sha256:"
)

var installContainers = []struct {
	name, image, prepare, email, display string
}{
	{"ubuntu", "buildpack-deps:noble-scm", "true", "ubuntu.ada@example.com", "Ubuntu Ada"},
	{"alpine", "alpine:3.22", "apk add --no-cache -q curl git util-linux-misc >/dev/null", "alpine.ada@example.com", "Alpine Ada"},
}

type installRun struct {
	where  string
	code   int
	output string
	binDir string
	binSHA string
}

type installWorld struct {
	publicURL        string
	releaseTag       string
	sessionCode      string
	rosterEmail      string
	serverURL        string
	release          *releaseServer
	home             string
	binDir           string
	target           platform
	unameFake        string
	noTTY            bool
	binOffPath       bool
	runs             []installRun
	stub             *versionStub
	cliVersion       string
	gitMissing       bool
	alsoInContainers bool
}

type versionStub struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
}

func (w *world) install() *installWorld {
	if w.installState == nil {
		w.installState = &installWorld{target: platform{runtime.GOOS, runtime.GOARCH}}
	}
	return w.installState
}

func (w *world) registerInstall(sc *godog.ScenarioContext) {
	sc.Step(`^an agentmarkd server at "([^"]*)" with AGENTMARK_PUBLIC_URL set to that URL$`, w.installServerAt)
	sc.Step(`^GitHub Release "([^"]*)" has agentmark archives for linux, darwin and windows on amd64 and arm64 with checksums.txt$`, w.githubRelease)
	sc.Step(`^session "([^"]*)" is open with "([^"]*)" on its roster$`, w.installSessionWithRoster)
	sc.Step(`^I GET "([^"]*)"$`, w.getInstallPath)
	sc.Step(`^the response is (\d+) with content type "([^"]*)"$`, w.responseWithContentType)
	sc.Step(`^the script contains AGENTMARK_URL "([^"]*)"$`, w.scriptContainsURL)
	sc.Step(`^the script pins release "([^"]*)"$`, w.scriptPinsRelease)
	sc.Step(`^a clean (\w+) (\w+) machine with git installed$`, w.cleanMachine)
	sc.Step(`^I run "(curl -fsSL [^"]*)"$`, w.runInstallCommand)
	sc.Step(`^the archive "([^"]*)" is downloaded and its SHA-256 matches checksums.txt$`, w.archiveDownloadedAndVerified)
	sc.Step(`^"agentmark" is installed to "([^"]*)"$`, w.installedTo)
	sc.Step(`^"agentmark join --server ([^ ]+) ([A-Z0-9-]+)(?: </dev/tty)?" starts and asks for my name on the terminal$`, w.joinAsksForName)
	sc.Step(`^"agentmark" is installed$`, w.installedToDefault)
	sc.Step(`^I am joined as "([^"]*)" without being asked anything$`, w.joinedByNameWithoutPrompt)
	sc.Step(`^no join is attempted$`, w.noJoinAttempted)
	sc.Step(`^the script prints "([^"]*)"$`, w.scriptPrints)
	sc.Step(`^"/dev/tty" cannot be opened, as in a CI job$`, w.noTerminal)
	sc.Step(`^"agentmark" is installed, no join runs, and the script prints "([^"]*)"$`, w.installedWithoutJoinPrinting)
	sc.Step(`^AGENTMARK_BIN_DIR is "([^"]*)"$`, w.customBinDir)
	sc.Step(`^I run the install script$`, w.runInstallScript)
	sc.Step(`^the downloaded archive does not match checksums.txt$`, w.tamperArchive)
	sc.Step(`^it exits non-zero with "([^"]*)"$`, w.exitsNonZeroWith)
	sc.Step(`^nothing is written to the install directory$`, w.installDirUntouched)
	sc.Step(`^a freebsd amd64 machine$`, w.freebsdMachine)
	sc.Step(`^it exits non-zero with "([^"]*)" and a link to the releases page$`, w.exitsWithReleasesLink)
	sc.Step(`^"~/.local/bin" is not on PATH$`, w.binDirOffPath)
	sc.Step(`^the install finishes$`, w.installFinishes)
	sc.Step(`^the script prints the exact line to add it to PATH$`, w.printsPathLine)
	sc.Step(`^it still runs the join with the absolute binary path$`, w.joinRanWithAbsolutePath)
	sc.Step(`^a Windows amd64 machine$`, w.windowsMachine)
	sc.Step(`^I download "([^"]*)" from the release and run "([^"]*)"$`, pendingUntil("manual, needs windows host"))
	sc.Step(`^I am joined exactly as on linux$`, pendingUntil("manual, needs windows host"))
	sc.Step(`^the server reports min_cli "([^"]*)"$`, w.serverReportsMinCLI)
	sc.Step(`^my CLI is "([^"]*)"$`, w.myCLIIs)
	sc.Step(`^I run any agentmark command against the server$`, w.runAnyCommand)
	sc.Step(`^git is not installed$`, w.gitNotInstalled)
	sc.Step(`^I run "agentmark start"$`, w.runStartWithoutGit)
	sc.Step(`^it exits non-zero with "([^"]*)" and makes no server call that starts the clock$`, w.exitsWithoutStartingClock)
	w.registerInstallNpm(sc)
}

func (w *world) installServerAt(publicURL string) error {
	iw := w.install()
	iw.publicURL = publicURL
	w.env["AGENTMARK_PUBLIC_URL"] = publicURL
	return nil
}

func (w *world) githubRelease(tag string) error {
	w.install().releaseTag = tag
	w.env["AGENTMARK_RELEASE_TAG"] = tag
	return nil
}

func (w *world) installSessionWithRoster(code, email string) error {
	iw := w.install()
	iw.sessionCode, iw.rosterEmail = code, email
	return nil
}

func (w *world) getInstallPath(path string) error {
	if err := w.boot(); err != nil {
		return err
	}
	w.response = w.app.Do(http.MethodGet, path, "", nil)
	return nil
}

func (w *world) responseWithContentType(status int, contentType string) error {
	if w.response.Code != status {
		return fmt.Errorf("status %d, want %d: %s", w.response.Code, status, w.response.Body)
	}
	if got := w.response.Header().Get("Content-Type"); got != contentType {
		return fmt.Errorf("Content-Type %q, want %q", got, contentType)
	}
	return nil
}

func (w *world) scriptContainsURL(url string) error {
	return bodyContains(w.response.Body.String(), "AGENTMARK_URL='"+url+"'\n")
}

func (w *world) scriptPinsRelease(tag string) error {
	return bodyContains(w.response.Body.String(), "AGENTMARK_RELEASE='"+tag+"'\n")
}

func bodyContains(body, want string) error {
	if !strings.Contains(body, want) {
		return fmt.Errorf("output lacks %q:\n%s", want, body)
	}
	return nil
}

func (w *world) cleanMachine(goos, goarch string) error {
	iw := w.install()
	iw.target = platform{goos, goarch}
	if !iw.native() {
		iw.unameFake = goos + " " + goarch
		iw.noTTY = true
	}
	iw.alsoInContainers = iw.target == platform{"linux", "amd64"} && requireDocker() == nil
	return nil
}

func (iw *installWorld) native() bool {
	return iw.target == platform{runtime.GOOS, runtime.GOARCH}
}

func (w *world) freebsdMachine() error {
	w.install().unameFake = "FreeBSD amd64"
	return nil
}

func (w *world) noTerminal() error {
	w.install().noTTY = true
	return nil
}

func (w *world) binDirOffPath() error {
	w.install().binOffPath = true
	return nil
}

func (w *world) customBinDir(dir string) error {
	w.install().binDir = w.hostPath(dir)
	return nil
}

func (w *world) tamperArchive() error {
	if err := w.ensureInstallServer(); err != nil {
		return err
	}
	w.install().release.tamper()
	return nil
}

func (w *world) ensureInstallServer() error {
	iw := w.install()
	if iw.serverURL != "" {
		return nil
	}
	fixture, err := releaseFor(iw.releaseTag)
	if err != nil {
		return err
	}
	l := w.loop()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	l.listener = listener
	w.env["AGENTMARK_PUBLIC_URL"] = "http://" + listener.Addr().String()
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.openLoopSession(iw.sessionCode); err != nil {
		return err
	}
	rows := [][2]string{{iw.rosterEmail, rosterName}}
	for _, container := range installContainers {
		rows = append(rows, [2]string{container.email, container.display})
	}
	if err := w.importRoster(rows...); err != nil {
		return err
	}
	iw.serverURL = l.url
	iw.release = newReleaseServer(fixture)
	w.cleanups = append(w.cleanups, iw.release.Close)
	iw.home = filepath.Join(w.root, "home")
	return os.MkdirAll(iw.home, 0o755)
}

func (iw *installWorld) localize(text string) string {
	return strings.ReplaceAll(text, iw.publicURL, iw.serverURL)
}

func (iw *installWorld) effectiveBinDir() string {
	if iw.binDir != "" {
		return iw.binDir
	}
	return filepath.Join(iw.home, ".local", "bin")
}

func (w *world) runInstallCommand(command string) error {
	if err := w.ensureInstallServer(); err != nil {
		return err
	}
	iw := w.install()
	command = iw.localize(command)
	iw.runs = nil
	run, err := iw.runOnHost(command)
	if err != nil {
		return err
	}
	iw.runs = append(iw.runs, run)
	if !iw.alsoInContainers {
		return nil
	}
	for _, container := range installContainers {
		run, err := iw.runInContainer(container.name, container.image, container.prepare, container.email, command)
		if err != nil {
			return err
		}
		iw.runs = append(iw.runs, run)
	}
	return nil
}

func (w *world) runInstallScript() error {
	return w.runInstallCommand("curl -fsSL " + w.install().publicURL + install.Path + " | sh")
}

func (w *world) installFinishes() error {
	iw := w.install()
	return w.runInstallCommand("curl -fsSL " + iw.publicURL + install.Path + " | sh -s " + iw.sessionCode)
}

func (iw *installWorld) hostEnv() []string {
	path := os.Getenv("PATH")
	if !iw.binOffPath {
		path = iw.effectiveBinDir() + string(os.PathListSeparator) + path
	}
	env := []string{
		"HOME=" + iw.home,
		"PATH=" + path,
		"XDG_CONFIG_HOME=" + filepath.Join(iw.home, ".config"),
		"TMPDIR=" + os.TempDir(),
		"AGENTMARK_DOWNLOAD_BASE=" + iw.release.URL,
	}
	if iw.binDir != "" {
		env = append(env, "AGENTMARK_BIN_DIR="+iw.binDir)
	}
	if iw.unameFake != "" {
		env = append(env, "AGENTMARK_INSTALL_UNAME="+iw.unameFake)
	}
	return env
}

func (iw *installWorld) runOnHost(command string) (installRun, error) {
	ctx, cancel := context.WithTimeout(context.Background(), installRunWait)
	defer cancel()
	var cmd *exec.Cmd
	if iw.noTTY {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	} else {
		if _, err := exec.LookPath("script"); err != nil {
			return installRun{}, fmt.Errorf("util-linux script is needed to give the install a terminal: %w", err)
		}
		cmd = exec.CommandContext(ctx, "script", "-q", "-e", "-c", command, os.DevNull)
	}
	cmd.Env = iw.hostEnv()
	cmd.Dir = iw.home
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	run, err := iw.converse(cmd, iw.rosterEmail)
	run.where = "host"
	run.binDir = iw.effectiveBinDir()
	if sum, sumErr := fileSHA256(filepath.Join(run.binDir, "agentmark")); sumErr == nil {
		run.binSHA = sum
	}
	return run, err
}

func (iw *installWorld) runInContainer(name, image, prepare, answer, command string) (installRun, error) {
	ctx, cancel := context.WithTimeout(context.Background(), installRunWait)
	defer cancel()
	inner := prepare + ` && script -q -e -c "$INSTALL_COMMAND" /dev/null; status=$?; ` +
		`echo "` + containerBinMarker + `$(sha256sum "$HOME/.local/bin/agentmark" 2>/dev/null | cut -d' ' -f1)"; exit $status`
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--network", "host",
		"-e", "INSTALL_COMMAND="+command,
		"-e", "AGENTMARK_DOWNLOAD_BASE="+iw.release.URL,
		image, "sh", "-c", inner)
	run, err := iw.converse(cmd, answer)
	run.where = name
	run.binDir = "/root/.local/bin"
	for _, line := range strings.Split(run.output, "\n") {
		if sum, ok := strings.CutPrefix(strings.TrimSpace(line), containerBinMarker); ok {
			run.binSHA = sum
		}
	}
	return run, err
}

func (iw *installWorld) converse(cmd *exec.Cmd, answer string) (installRun, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return installRun{}, err
	}
	output := &promptWatcher{prompt: namePrompt, answered: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		return installRun{}, err
	}
	go func() {
		<-output.answered
		_, _ = io.WriteString(stdin, answer+"\n")
	}()
	waitErr := cmd.Wait()
	output.close()
	_ = stdin.Close()
	run := installRun{output: strings.ReplaceAll(output.String(), "\r\n", "\n")}
	var exitErr *exec.ExitError
	switch {
	case errors.As(waitErr, &exitErr):
		run.code = exitErr.ExitCode()
	case waitErr != nil:
		return run, fmt.Errorf("%v: %w\n%s", cmd.Args, waitErr, run.output)
	}
	return run, nil
}

type promptWatcher struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	prompt   string
	answered chan struct{}
	once     sync.Once
}

func (p *promptWatcher) Write(chunk []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n, err := p.buf.Write(chunk)
	if strings.Contains(p.buf.String(), p.prompt) {
		p.once.Do(func() { close(p.answered) })
	}
	return n, err
}

func (p *promptWatcher) close() { p.once.Do(func() { close(p.answered) }) }

func (p *promptWatcher) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}

func (iw *installWorld) eachRun(check func(installRun) error) error {
	if len(iw.runs) == 0 {
		return errors.New("the install script has not run")
	}
	for _, run := range iw.runs {
		if err := check(run); err != nil {
			return fmt.Errorf("%s: %w\n%s", run.where, err, run.output)
		}
	}
	return nil
}

func (w *world) archiveDownloadedAndVerified(archive string) error {
	iw := w.install()
	for _, asset := range []string{archive, "checksums.txt"} {
		if !iw.release.served(asset) {
			return fmt.Errorf("%s was not downloaded from the release", asset)
		}
	}
	want := release.binarySHA256[iw.target]
	return iw.eachRun(func(run installRun) error {
		if run.binSHA != want {
			return fmt.Errorf("installed binary sha256 %q, want the %s release binary %q", run.binSHA, iw.target, want)
		}
		return nil
	})
}

func (w *world) installedTo(dir string) error {
	iw := w.install()
	return iw.eachRun(func(run installRun) error {
		want := w.hostPath(dir)
		if run.where != "host" {
			want = strings.Replace(dir, "~", "/root", 1)
		}
		if run.binDir != want || run.binSHA == "" {
			return fmt.Errorf("agentmark is not installed to %s (binary dir %s)", want, run.binDir)
		}
		if run.where == "host" {
			return executable(filepath.Join(want, "agentmark"))
		}
		return nil
	})
}

func (w *world) hostPath(dir string) string {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		return filepath.Join(w.install().home, rest)
	}
	return filepath.Join(w.root, "fs", dir)
}

func executable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("%s is not executable: %v", path, info.Mode())
	}
	return nil
}

func (w *world) installedToDefault() error {
	iw := w.install()
	return iw.eachRun(func(run installRun) error {
		if run.code != 0 || run.binSHA == "" {
			return fmt.Errorf("exit %d, agentmark not installed", run.code)
		}
		return nil
	})
}

func (w *world) joinAsksForName(server, code string) error {
	iw := w.install()
	if !iw.native() {
		return fmt.Errorf("%w: running the installed %s binary needs a %s host; archive selection, checksum and install are verified", godog.ErrPending, iw.target, iw.target)
	}
	if server != iw.publicURL || code != iw.sessionCode {
		return fmt.Errorf("scenario joins %s %s, background has %s %s", server, code, iw.publicURL, iw.sessionCode)
	}
	return iw.eachRun(func(run installRun) error {
		if run.code != 0 {
			return fmt.Errorf("exit %d", run.code)
		}
		for _, want := range []string{namePrompt, joinedLine} {
			if !strings.Contains(run.output, want) {
				return fmt.Errorf("output lacks %q", want)
			}
		}
		return nil
	})
}

func (w *world) joinedByNameWithoutPrompt(name string) error {
	iw := w.install()
	if err := iw.eachRun(func(run installRun) error {
		if run.code != 0 {
			return fmt.Errorf("exit %d", run.code)
		}
		if strings.Contains(run.output, namePrompt) {
			return errors.New("the install asked for a name it was already given")
		}
		return bodyContains(run.output, joinedLine+" ")
	}); err != nil {
		return err
	}
	participant, err := w.participantNamed(name)
	if err != nil {
		return err
	}
	if participant.GetString("display_name") != name || participant.GetDateTime("claimed_at").IsZero() {
		return fmt.Errorf("participant shows %q, claimed_at %v", participant.GetString("display_name"), participant.GetDateTime("claimed_at"))
	}
	return nil
}

func (w *world) noJoinAttempted() error {
	iw := w.install()
	if count := w.loop().requestCount(http.MethodPost + " " + joinPath); count != 0 {
		return fmt.Errorf("%d join requests reached the server", count)
	}
	return iw.eachRun(func(run installRun) error {
		if strings.Contains(run.output, namePrompt) {
			return errors.New("the join prompt appeared")
		}
		return nil
	})
}

func (w *world) scriptPrints(text string) error {
	iw := w.install()
	want := iw.localize(text)
	return iw.eachRun(func(run installRun) error { return bodyContains(run.output, want) })
}

func (w *world) installedWithoutJoinPrinting(text string) error {
	if err := w.installedToDefault(); err != nil {
		return err
	}
	if err := w.noJoinAttempted(); err != nil {
		return err
	}
	return w.scriptPrints(text)
}

func (w *world) exitsNonZeroWith(message string) error {
	iw := w.install()
	return iw.eachRun(func(run installRun) error {
		if run.code == 0 {
			return errors.New("exited 0")
		}
		return bodyContains(run.output, message)
	})
}

func (w *world) installDirUntouched() error {
	iw := w.install()
	archive := iw.target.archiveName(release.version())
	if !iw.release.served(archive) {
		return fmt.Errorf("%s was never downloaded, so the mismatch was not exercised", archive)
	}
	dir := iw.effectiveBinDir()
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("%s has %d entries after a failed install", dir, len(entries))
	}
	return nil
}

func (w *world) exitsWithReleasesLink(message string) error {
	if err := w.exitsNonZeroWith(message); err != nil {
		return err
	}
	return w.install().eachRun(func(run installRun) error { return bodyContains(run.output, releasesPageURL) })
}

func (w *world) printsPathLine() error {
	iw := w.install()
	line := `export PATH="` + iw.effectiveBinDir() + `:$PATH"`
	return iw.eachRun(func(run installRun) error { return bodyContains(run.output, line) })
}

func (w *world) joinRanWithAbsolutePath() error {
	iw := w.install()
	if _, err := exec.LookPath("agentmark"); err == nil {
		return errors.New("an agentmark on the test PATH would hide a relative join")
	}
	return w.joinAsksForName(iw.publicURL, iw.sessionCode)
}

func (w *world) windowsMachine() error {
	iw := w.install()
	fixture, err := releaseFor(iw.releaseTag)
	if err != nil {
		return err
	}
	archive := platform{"windows", "amd64"}.archiveName(fixture.version())
	if _, ok := fixture.binarySHA256[platform{"windows", "amd64"}]; !ok {
		return fmt.Errorf("release has no %s", archive)
	}
	_, err = os.Stat(fixture.assetPath(archive))
	return err
}

func (w *world) serverReportsMinCLI(minimum string) error {
	iw := w.install()
	stub := &versionStub{}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.paths = append(stub.paths, r.Method+" "+r.URL.Path)
		stub.mu.Unlock()
		if r.URL.Path != versionPath {
			http.Error(rw, "unexpected call", http.StatusTeapot)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(rw, `{"server":"v0.3.0","min_cli":%q,"release_tag":"v0.3.0"}`, minimum)
	}))
	iw.stub = stub
	w.cleanups = append(w.cleanups, stub.Close)
	return nil
}

func (w *world) myCLIIs(version string) error {
	w.install().cliVersion = version
	return nil
}

func (w *world) runAnyCommand() error {
	iw := w.install()
	binary := filepath.Join(w.root, "cli-"+iw.cliVersion, "agentmark")
	if err := buildCLIFor(platform{runtime.GOOS, runtime.GOARCH}, iw.cliVersion, binary); err != nil {
		return err
	}
	home := filepath.Join(w.root, "old-cli-home")
	commands := [][]string{
		{"--server", iw.stub.URL, "status"},
		{"--server", iw.stub.URL, "start"},
		{"--server", iw.stub.URL, "submit"},
		{"join", "--server", iw.stub.URL, "--email", iw.rosterEmail, iw.sessionCode},
	}
	iw.runs = nil
	for _, args := range commands {
		ctx, cancel := context.WithTimeout(context.Background(), cliRunWait)
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "PATH=" + os.Getenv("PATH")}
		run, err := iw.converse(cmd, iw.rosterEmail)
		cancel()
		if err != nil {
			return err
		}
		run.where = strings.Join(args, " ")
		iw.runs = append(iw.runs, run)
	}
	iw.stub.mu.Lock()
	defer iw.stub.mu.Unlock()
	for _, path := range iw.stub.paths {
		if path != http.MethodGet+" "+versionPath {
			return fmt.Errorf("an old CLI called %s", path)
		}
	}
	return nil
}

func (w *world) gitNotInstalled() error {
	w.install().gitMissing = true
	return nil
}

func (w *world) runStartWithoutGit() error {
	iw := w.install()
	if !iw.gitMissing {
		return errors.New("only the git-missing scenario runs agentmark start here")
	}
	if err := w.ensureInstallServer(); err != nil {
		return err
	}
	ada := w.personFor(iw.rosterEmail, rosterName)
	if err := w.joined(ada); err != nil {
		return err
	}
	noGit := filepath.Join(w.root, "no-git-bin")
	if err := os.MkdirAll(noGit, 0o755); err != nil {
		return err
	}
	l := w.loop()
	l.extraEnv = append(l.extraEnv, "PATH="+noGit)
	result, err := w.runCLI(ada, "", "", "start")
	if err != nil {
		return err
	}
	iw.runs = []installRun{{where: "agentmark start", code: result.code, output: result.output()}}
	return nil
}

func (w *world) exitsWithoutStartingClock(message string) error {
	if err := w.exitsNonZeroWith(message); err != nil {
		return err
	}
	if count := w.loop().requestCount(http.MethodPost + " " + startPath); count != 0 {
		return fmt.Errorf("%d start calls reached the server", count)
	}
	runs, err := w.runsOf(w.personFor(w.install().rosterEmail, rosterName))
	if err != nil {
		return err
	}
	if len(runs) != 0 {
		return fmt.Errorf("%d runs exist; the clock started", len(runs))
	}
	return nil
}
