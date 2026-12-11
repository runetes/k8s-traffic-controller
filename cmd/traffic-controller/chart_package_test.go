package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

const (
	packageScript = "hack/package-chart.sh"
	chartDir      = "helm-chart/traffic-controller"
	crdFile       = "config/crd/bases/ingress.runetes.dev_clusteringressservicednsweights.yaml"
)

// TestChartPackage verifies what the CI publishes: the versions and image it is asked for, the CRD
// (a symlink in git) and the source repository, without touching the tracked chart.
func TestChartPackage(t *testing.T) {
	skipWithoutHelm(t)
	before := chartFiles(t)

	dir := t.TempDir()
	image := "ghcr.io/runetes/k8s-traffic-controller:1.2.3"
	out, err := exec.Command("../../"+packageScript, "1.2.3", "4.5.6", image, dir).CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Equal(t, before, chartFiles(t))
	pkg := filepath.Join(dir, "traffic-controller-1.2.3.tgz")

	var metadata struct {
		Version    string   `json:"version"`
		AppVersion string   `json:"appVersion"`
		Sources    []string `json:"sources"`
	}
	require.NoError(t, yaml.Unmarshal(helmOutput(t, "show", "chart", pkg), &metadata))
	assert.Equal(t, "1.2.3", metadata.Version)
	assert.Equal(t, "4.5.6", metadata.AppVersion)
	assert.Equal(t, []string{"https://github.com/runetes/k8s-traffic-controller"}, metadata.Sources)

	rendered := helmOutput(t, "template", "test", pkg, "--show-only", "templates/deployment.yaml")
	assert.Contains(t, string(rendered), "image: "+image+"\n")

	crd, err := os.ReadFile("../../" + crdFile)
	require.NoError(t, err)
	assert.Contains(t, string(helmOutput(t, "show", "crds", pkg)), strings.TrimSpace(string(crd)))
}

// TestChartPackageFailsWithoutImageValue: a chart whose default image can't be set must not be
// published with another image.
func TestChartPackageFailsWithoutImageValue(t *testing.T) {
	root := t.TempDir()
	script, err := os.ReadFile("../../" + packageScript)
	require.NoError(t, err)
	chart := filepath.Join(root, chartDir)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "hack"), 0o750))
	require.NoError(t, os.MkdirAll(chart, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, packageScript), script, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(chart, "values.yaml"), []byte("image:\n   repository: renamed\n"), 0o600))

	out, err := exec.Command(filepath.Join(root, packageScript), "1.2.3", "1.2.3", "example.com/image:1.2.3", t.TempDir()).CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(out), "image.fullyQualifiedURL")
}

// chartFiles returns the content of every file of the tracked chart, and the target of its symlinks.
func chartFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir("../../"+chartDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			files[path] = "-> " + target
			return err
		}
		content, err := os.ReadFile(path)
		files[path] = string(content)
		return err
	})
	require.NoError(t, err)
	return files
}

func skipWithoutHelm(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm not installed")
	}
}

func helmOutput(t *testing.T, args ...string) []byte {
	t.Helper()
	out, err := exec.Command("helm", args...).Output()
	require.NoError(t, err)
	return out
}
