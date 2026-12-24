// Command extract is the extractor of the package-architecture projection: the
// module's packages and their imports of each other, as the linux/amd64 build
// sees them on any host. It uses only the standard library and runs neither the
// go command nor repository code, so it needs no module downloads.
// Test files are left out.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/build"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type entity struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	Label    string            `json:"label"`
	Data     map[string]string `json:"data"`
	Evidence []evidence        `json:"evidence"`
}

type evidence struct {
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

type relationship struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	From string `json:"from"`
	To   string `json:"to"`
}

func main() {
	var request struct {
		Repository struct {
			Root string `json:"root"`
		} `json:"repository"`
	}
	err := json.NewDecoder(os.Stdin).Decode(&request)
	if err == nil {
		err = extract(request.Repository.Root)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "package-architecture:", err)
		os.Exit(1)
	}
}

func extract(root string) error {
	module, err := modulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return err
	}
	linux := build.Default
	linux.GOOS, linux.GOARCH, linux.CgoEnabled = "linux", "amd64", false

	entities, relationships := []entity{}, []relationship{}
	err = filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if dir != root && skipped(dir, d.Name()) {
			return filepath.SkipDir
		}
		pkg, err := linux.ImportDir(dir, 0)
		var noGo *build.NoGoError
		if errors.As(err, &noGo) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read package in %s: %w", dir, err)
		}
		if len(pkg.GoFiles) == 0 {
			return nil // only test files
		}
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			return fmt.Errorf("locate %s: %w", dir, err)
		}
		rel = filepath.ToSlash(rel)
		id := "package:" + path.Join(module, rel)
		label, kind := rel, "package"
		if rel == "." {
			label = path.Base(module)
		}
		if pkg.IsCommand() {
			kind = "command"
		}
		entities = append(entities, entity{
			ID: id, Kind: kind, Label: label, Data: map[string]string{"path": rel},
			Evidence: []evidence{{Kind: "file", Source: path.Join(rel, pkg.GoFiles[0])}},
		})
		for _, imported := range pkg.Imports {
			if imported == module || strings.HasPrefix(imported, module+"/") {
				to := "package:" + imported
				relationships = append(relationships, relationship{ID: "imports:" + id + ":" + to, Kind: "imports", From: id, To: to})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"protocolVersion": 0,
		"schema":          "architecture/v0",
		"entities":        entities,
		"relationships":   relationships,
	})
}

// skipped reports whether ./... leaves dir out: hidden directories, test data
// and nested modules.
func skipped(dir, name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor" {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

func modulePath(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read module path: %w", err)
	}
	for line := range strings.Lines(string(data)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("no module line in %s", file)
}
