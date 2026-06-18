package handlers

import (
	"fmt"
	"net/http"
	"regexp"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Input length bounds (CWE-20). Generous enough for legitimate values, tight
// enough to reject abuse.
const (
	maxUsernameLen = 32  // MySQL account name limit
	maxHostLen     = 255 // MySQL host part / DNS name
	maxNameLen     = 255 // cluster / database / table identifiers
)

var (
	// usernameRe allows letters, digits, and the common safe punctuation used
	// in MySQL account names. Quotes/backslashes/whitespace are rejected.
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.$@-]+$`)
	// mysqlHostRe allows hostnames, IPs, CIDR notation, and MySQL wildcards (% and _).
	mysqlHostRe = regexp.MustCompile(`^[A-Za-z0-9_.:%-/]+$`)
)

// validateUsername checks a MySQL account username.
func validateUsername(s string) error {
	if s == "" || len(s) > maxUsernameLen || !usernameRe.MatchString(s) {
		return fmt.Errorf("invalid username: must be 1-%d chars of letters, digits, or _.$@-", maxUsernameLen)
	}
	return nil
}

// validateMySQLHost checks a MySQL host specifier (e.g. "%", "10.0.0.1", "app.db").
func validateMySQLHost(s string) error {
	if s == "" || len(s) > maxHostLen || !mysqlHostRe.MatchString(s) {
		return fmt.Errorf("invalid host: must be 1-%d chars of letters, digits, or _.:%%-", maxHostLen)
	}
	return nil
}

// respondInternal logs the real error server-side and returns a generic message
// to the client so internal details (hostnames, driver errors, stack context)
// are never disclosed (CWE-209).
func respondInternal(w http.ResponseWriter, log *logger.Logger, status int, publicMsg string, err error) {
	if log != nil {
		log.Error().Err(err).Int("status", status).Msg(publicMsg)
	}
	respondError(w, status, publicMsg)
}
