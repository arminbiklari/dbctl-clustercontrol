package app

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"time"

	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/crypto"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/logger"
)

func secondsDuration(secs int) time.Duration {
	return time.Duration(secs) * time.Second
}

// loadCipher builds an AES-256-GCM cipher. directKey (base64) takes precedence;
// falls back to os.Getenv(envVar). Returns nil when absent or invalid — PMM
// password storage is then unavailable but the daemon still starts.
func loadCipher(directKey, envVar string, log *logger.Logger) *crypto.Cipher {
	raw := directKey
	source := "credentials.encryption_key"
	if raw == "" {
		if envVar == "" {
			envVar = "DBCTL_ENCRYPTION_KEY"
		}
		source = "env:" + envVar
		raw = os.Getenv(envVar)
	}
	if raw == "" {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		log.Warn().Str("source", source).Msg("encryption key is not valid base64 — PMM password storage disabled")
		return nil
	}
	if len(key) != 32 {
		log.Warn().Str("source", source).Msg("encryption key not 32 bytes — PMM password storage disabled")
		return nil
	}
	c, err := crypto.NewCipher(key)
	if err != nil {
		log.Warn().Err(err).Msg("could not init cipher — PMM password storage disabled")
		return nil
	}
	return c
}

// resolveJWTSecret returns the access-token signing key.
func resolveJWTSecret(configured string) (secret []byte, ephemeral bool) {
	if configured != "" {
		return []byte(configured), false
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		copy(b, []byte("dbctl-ephemeral-fallback-key-0000"))
	}
	return b, true
}

// lagThreshold returns the configured replication-lag breach threshold, defaulting to 30s.
func lagThreshold(v int64) int64 {
	if v <= 0 {
		return 30
	}
	return v
}

// parseDuration parses a Go duration string, falling back to def on error or empty input.
func parseDuration(s string, def time.Duration) time.Duration {
	if s == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return def
	}
	return d
}
