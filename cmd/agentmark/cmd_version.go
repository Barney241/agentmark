package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const versionCheckTimeout = 5 * time.Second

type serverVersion struct {
	Server     string `json:"server"`
	MinCLI     string `json:"min_cli"`
	ReleaseTag string `json:"release_tag"`
}

func init() {
	clicmd.Register(clicmd.Command{Name: "version", Summary: "Print the CLI version and check it against the server", Run: runVersion})
}

func runVersion(ctx context.Context, env *clicmd.Env, _ []string) error {
	fmt.Fprintln(env.Stdout, "agentmark", env.Version)
	if env.Server == "" {
		return nil
	}
	remote, err := fetchServerVersion(ctx, env.Server)
	if err != nil {
		return fmt.Errorf("check server version: %w", err)
	}
	fmt.Fprintln(env.Stdout, "server", remote.Server)
	if olderThan(env.Version, remote.MinCLI) {
		return fmt.Errorf("this CLI (%s) is older than the server's minimum %s; install %s", env.Version, remote.MinCLI, remote.ReleaseTag)
	}
	return nil
}

func fetchServerVersion(ctx context.Context, server string) (serverVersion, error) {
	ctx, cancel := context.WithTimeout(ctx, versionCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server+"/api/am/version", nil)
	if err != nil {
		return serverVersion{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return serverVersion{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return serverVersion{}, fmt.Errorf("GET /api/am/version: %s", resp.Status)
	}
	var remote serverVersion
	return remote, json.NewDecoder(resp.Body).Decode(&remote)
}

func olderThan(current, minimum string) bool {
	have, haveOK := semver(current)
	want, wantOK := semver(minimum)
	if !haveOK || !wantOK {
		return false
	}
	for i := range have {
		if have[i] != want[i] {
			return have[i] < want[i]
		}
	}
	return false
}

func semver(v string) ([3]int, bool) {
	var parts [3]int
	core, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	fields := strings.Split(core, ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}
