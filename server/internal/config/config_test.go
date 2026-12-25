package config_test

// Spec 0005 items 1, 2 and 12: startup configuration.

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/config"
)

const secret32 = "0123456789abcdef0123456789abcdef"

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func samples(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "levels", "samples"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadProduction(t *testing.T) { // items 1, 12
	cfg, err := config.Load(env(map[string]string{"APP_ENV": "production", "LEVELS_DIR": samples(t), "SESSION_SECRET": secret32}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Production || cfg.LevelsDir != samples(t) || cfg.SecretGenerated || !bytes.Equal(cfg.SessionSecret, []byte(secret32)) {
		t.Errorf("Production %v LevelsDir %q SecretGenerated %v secret %d bytes", cfg.Production, cfg.LevelsDir, cfg.SecretGenerated, len(cfg.SessionSecret))
	}
	if len(cfg.Levels) != 2 || cfg.Levels[0].Level.Name != "sample-linear" || cfg.Levels[1].Level.Name != "sample-parallel" {
		t.Errorf("Levels: got %d, want the two samples in name order", len(cfg.Levels))
	}
}

func TestLoadProductionRefusesAMissingOrShortSecret(t *testing.T) { // item 12
	for name, secret := range map[string]string{"missing": "", "31 bytes": secret32[:31]} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{"APP_ENV": "production", "LEVELS_DIR": samples(t), "SESSION_SECRET": secret}))
			if err == nil || !strings.Contains(err.Error(), "SESSION_SECRET") {
				t.Errorf("err = %v, want an error naming SESSION_SECRET", err)
			}
		})
	}
}

func TestLoadProductionRequiresLevelsDir(t *testing.T) { // item 1
	_, err := config.Load(env(map[string]string{"APP_ENV": "production", "SESSION_SECRET": secret32}))
	if err == nil || !strings.Contains(err.Error(), "LEVELS_DIR") {
		t.Errorf("err = %v, want an error naming LEVELS_DIR", err)
	}
}

func TestLoadOutsideProductionMakesARandomSecret(t *testing.T) { // item 12
	a, err := config.Load(env(map[string]string{"LEVELS_DIR": samples(t)}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	b, err := config.Load(env(map[string]string{"LEVELS_DIR": samples(t)}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if a.Production || !a.SecretGenerated || len(a.SessionSecret) != 32 {
		t.Errorf("Production %v SecretGenerated %v secret %d bytes, want false, true, 32", a.Production, a.SecretGenerated, len(a.SessionSecret))
	}
	if bytes.Equal(a.SessionSecret, b.SessionSecret) {
		t.Error("two processes got the same random secret")
	}
}

func TestLoadOutsideProductionRefusesAShortSecret(t *testing.T) { // item 12
	_, err := config.Load(env(map[string]string{"LEVELS_DIR": samples(t), "SESSION_SECRET": "short"}))
	if err == nil || !strings.Contains(err.Error(), "SESSION_SECRET") {
		t.Errorf("err = %v, want an error naming SESSION_SECRET", err)
	}
}

func TestLoadDefaultsLevelsDirOutsideProduction(t *testing.T) { // item 1
	t.Chdir(filepath.Join("..", "..")) // server/, where the server runs from in development
	cfg, err := config.Load(env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LevelsDir != "../levels/samples" || len(cfg.Levels) != 2 {
		t.Errorf("LevelsDir %q with %d levels, want ../levels/samples with 2", cfg.LevelsDir, len(cfg.Levels))
	}
}

func TestLoadFailsOnABadLevelDirectory(t *testing.T) { // item 1
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("name: broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := config.Load(env(map[string]string{"LEVELS_DIR": dir}))
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("err = %v, want an error naming the broken file", err)
	}
}

func TestDockerfileShipsTheSamples(t *testing.T) { // item 2
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^COPY .*levels/samples`).Match(data) {
		t.Error("the Dockerfile does not copy levels/samples into the image")
	}
	if !regexp.MustCompile(`(?m)^(ENV\s+|\s+)LEVELS_DIR[= ]`).Match(data) {
		t.Error("the Dockerfile does not set LEVELS_DIR")
	}
}
