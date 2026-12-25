// Package config reads the server's startup configuration from the environment, once, in
// main (spec 0005 items 1 and 12). Every problem is an error at startup, never at the first
// request.
package config

import (
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/vschetko/ship-it/server/internal/level"
)

// MinSecretBytes is the shortest session secret accepted: 256 bits for HMAC-SHA256.
const MinSecretBytes = 32

// DevLevelsDir is where the levels are outside production: the samples, seen from server/.
const DevLevelsDir = "../levels/samples"

// Config is the server's startup configuration.
type Config struct {
	Production      bool
	LevelsDir       string
	Levels          []level.File
	SessionSecret   []byte
	SecretGenerated bool // no SESSION_SECRET outside production: a random one, lost on restart
}

// Load reads APP_ENV, LEVELS_DIR and SESSION_SECRET through getenv and loads the levels.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{Production: getenv("APP_ENV") == "production", LevelsDir: getenv("LEVELS_DIR")}
	if cfg.LevelsDir == "" {
		if cfg.Production {
			return Config{}, errors.New("config: LEVELS_DIR is required in production")
		}
		cfg.LevelsDir = DevLevelsDir
	}
	secret := getenv("SESSION_SECRET")
	switch {
	case secret == "" && !cfg.Production:
		cfg.SessionSecret = make([]byte, MinSecretBytes)
		if _, err := rand.Read(cfg.SessionSecret); err != nil {
			return Config{}, fmt.Errorf("config: generate a session secret: %w", err)
		}
		cfg.SecretGenerated = true
	case len(secret) < MinSecretBytes:
		// A short secret is refused even outside production: it is a mistake, not a choice.
		return Config{}, fmt.Errorf("config: SESSION_SECRET must be at least %d bytes", MinSecretBytes)
	default:
		cfg.SessionSecret = []byte(secret)
	}
	levels, err := level.LoadDir(cfg.LevelsDir)
	if err != nil {
		return Config{}, fmt.Errorf("config: LEVELS_DIR: %w", err)
	}
	cfg.Levels = levels
	return cfg, nil
}
