package fixture

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func fileDigests(dir string) (map[string]string, error) {
	digests := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ManifestFile {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		digests[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	return digests, err
}

func WriteManifest(dir string) error {
	digests, err := fileDigests(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(digests))
	for name := range digests {
		names = append(names, name)
	}
	sort.Strings(names)
	var out bytes.Buffer
	for _, name := range names {
		fmt.Fprintf(&out, "%s  %s\n", digests[name], name)
	}
	return os.WriteFile(filepath.Join(dir, ManifestFile), out.Bytes(), 0o644)
}

func readManifest(dir string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return nil, err
	}
	listed := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		digest, name, ok := strings.Cut(scanner.Text(), "  ")
		if !ok || len(digest) != sha256.Size*2 {
			return nil, fmt.Errorf("%s: malformed line %q", ManifestFile, scanner.Text())
		}
		listed[name] = digest
	}
	return listed, scanner.Err()
}

func VerifyManifest(dir string) error {
	listed, err := readManifest(dir)
	if err != nil {
		return err
	}
	actual, err := fileDigests(dir)
	if err != nil {
		return err
	}
	var problems []string
	for name, digest := range listed {
		switch got, ok := actual[name]; {
		case !ok:
			problems = append(problems, name+" is listed but missing")
		case got != digest:
			problems = append(problems, name+" was edited")
		}
	}
	for name := range actual {
		if _, ok := listed[name]; !ok {
			problems = append(problems, name+" is not in the manifest")
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return fmt.Errorf("%s: %s (re-record or run `go run ./e2e/cmd/e2e manifest %s`)", dir, strings.Join(problems, "; "), dir)
}
