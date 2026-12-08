package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Barney241/agentmark/e2e/fixture"
	"github.com/Barney241/agentmark/internal/packtest"
)

func init() {
	register("manifest", "rewrite MANIFEST.sha256 for the given fixture dirs", runManifest)
	register("golden", "check every fixture against its golden trajectory (-update rewrites them)", runGolden)
	register("check", "verify manifests, golden trajectories and the personal-data scan for every fixture", runCheck)
}

func runManifest(_ context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: e2e manifest <fixture dir>...")
	}
	for _, dir := range args {
		if err := fixture.WriteManifest(dir); err != nil {
			return err
		}
		fmt.Println("wrote", filepath.Join(dir, fixture.ManifestFile))
	}
	return nil
}

func fixturesFlag(name string) (*string, func([]string) error) {
	flags := newFlags(name)
	dir := flags.String("fixtures", envOr("AGENTMARK_E2E_FIXTURES", filepath.Join(packtest.RepoRoot(), "e2e", "fixtures")), "fixtures dir (AGENTMARK_E2E_FIXTURES)")
	return dir, flags.Parse
}

func runGolden(_ context.Context, args []string) error {
	flags := newFlags("golden")
	dir := flags.String("fixtures", envOr("AGENTMARK_E2E_FIXTURES", filepath.Join(packtest.RepoRoot(), "e2e", "fixtures")), "fixtures dir (AGENTMARK_E2E_FIXTURES)")
	update := flags.Bool("update", false, "rewrite golden trajectories and manifests")
	if err := flags.Parse(args); err != nil {
		return err
	}
	fixtures, err := fixture.Discover(*dir)
	if err != nil {
		return err
	}
	var failed []error
	for _, fx := range fixtures {
		if *update {
			if err := fx.WriteGolden(); err != nil {
				return err
			}
			if err := fixture.WriteManifest(fx.Dir); err != nil {
				return err
			}
			fmt.Println("updated", fx.Name())
			continue
		}
		if err := fx.CheckGolden(); err != nil {
			failed = append(failed, err)
			continue
		}
		fmt.Println("ok", fx.Name())
	}
	return errors.Join(failed...)
}

func runCheck(_ context.Context, args []string) error {
	dir, parse := fixturesFlag("check")
	if err := parse(args); err != nil {
		return err
	}
	fixtures, err := fixture.Discover(*dir)
	if err != nil {
		return err
	}
	if len(fixtures) == 0 {
		return fmt.Errorf("no fixtures under %s", *dir)
	}
	var failed []error
	for _, fx := range fixtures {
		failed = append(failed, fixture.VerifyManifest(fx.Dir), fx.CheckGolden(), fixture.ScanPersonal(fx.Dir, fixture.CurrentIdentity()))
	}
	if err := errors.Join(failed...); err != nil {
		return err
	}
	fmt.Printf("%d fixture(s): manifests, golden trajectories and personal-data scan ok\n", len(fixtures))
	return nil
}
