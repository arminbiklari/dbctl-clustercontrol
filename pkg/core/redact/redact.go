// Package redact holds shared secret-masking helpers. They strip credential-like
// substrings (DSN passwords, SET ... password=, (SOURCE|MASTER)_PASSWORD=,
// IDENTIFIED BY '…') from arbitrary strings so secrets never reach logs, error
// messages, or any payload sent off-host (e.g. to an LLM).
//
// These functions were originally private to pkg/core/logger; they live here so
// both the logger and the AI advisor's redaction firewall share one implementation.
package redact

import "strings"

// String replaces password-like substrings in s with ***. Patterns cover DSNs,
// SET ... password=, PASSWORD='…', and IDENTIFIED BY '…' (CREATE/ALTER USER).
func String(s string) string {
	s = Pattern(s, "password=", " ")
	s = Pattern(s, "PASSWORD='", "'")
	s = Pattern(s, "PASSWORD=\"", "\"")
	// CREATE USER / ALTER USER ... IDENTIFIED BY 'secret'
	s = Pattern(s, "IDENTIFIED BY '", "'")
	s = Pattern(s, "IDENTIFIED BY \"", "\"")
	// DSN: user:password@host — mask the password portion
	s = DSN(s)
	return s
}

// Pattern masks the text between prefix and the next suffix with ***. Matching of
// prefix is case-insensitive; if suffix is not found, everything after prefix is
// masked.
func Pattern(s, prefix, suffix string) string {
	idx := strings.Index(strings.ToLower(s), strings.ToLower(prefix))
	if idx == -1 {
		return s
	}
	start := idx + len(prefix)
	end := strings.Index(s[start:], suffix)
	if end == -1 {
		return s[:start] + "***"
	}
	return s[:start] + "***" + s[start+end:]
}

// DSN masks the password portion of a mysql DSN (user:password@protocol(host:port)/db).
func DSN(s string) string {
	atIdx := strings.Index(s, "@")
	if atIdx == -1 {
		return s
	}
	colonIdx := strings.LastIndex(s[:atIdx], ":")
	if colonIdx == -1 {
		return s
	}
	return s[:colonIdx+1] + "***" + s[atIdx:]
}
