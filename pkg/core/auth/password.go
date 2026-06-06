package auth

import (
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// hashPassword returns a bcrypt hash at the default cost. bcrypt silently
// truncates input at 72 bytes, so longer passphrases are rejected at the
// validation layer rather than being weakened here.
func hashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// verifyPassword reports whether plain matches the stored bcrypt hash. The
// comparison is constant-time within bcrypt itself.
func verifyPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// validatePassword enforces minimum strength. Kept simple (length only) on
// purpose: complexity rules push users toward predictable patterns, while a
// 12-char minimum is the modern baseline. bcrypt's 72-byte cap is respected.
func validatePassword(plain string) error {
	if utf8.RuneCountInString(plain) < MinPasswordLen {
		return ErrWeakPassword
	}
	if len(plain) > 72 {
		return ErrWeakPassword // bcrypt ignores bytes past 72; refuse rather than silently truncate
	}
	return nil
}
