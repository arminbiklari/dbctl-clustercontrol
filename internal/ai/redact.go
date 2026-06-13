package ai

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/redact"
)

// reAccount matches MySQL account syntax 'user'@'host' (as it appears in GRANT
// output and security findings).
var reAccount = regexp.MustCompile(`'([^']*)'@'([^']*)'`)

// reIPv4 matches a bare IPv4 address.
var reIPv4 = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

// reIPv6 matches full-form IPv6 (6-8 hex groups, which also covers MAC-style
// tokens — masking those is acceptable) and compressed "::" forms with at least
// one hex group on each side. Deliberately does NOT match a bare "::" or
// one-sided compression so SQL casts like `col::text` survive. A rare false
// positive is harmless: it becomes a host alias and Restore() maps it back.
var reIPv6 = regexp.MustCompile(
	`\b(?:[0-9a-fA-F]{1,4}:){5,7}[0-9a-fA-F]{1,4}\b` +
		`|\b(?:[0-9a-fA-F]{1,4}:){1,6}:[0-9a-fA-F]{1,4}(?::[0-9a-fA-F]{1,4}){0,5}\b`)

// RedactionReport summarises what the firewall masked in one assembly pass. It is
// attached to advice/score responses and written to the audit log so operators can
// see the firewall ran without exposing what was redacted.
type RedactionReport struct {
	Masked     int      `json:"masked"`
	Categories []string `json:"categories"`
}

// Firewall scrubs sensitive data from evidence text BEFORE it is sent to the LLM.
// It enforces the two confirmed redaction categories:
//
//   - credentials & secrets — delegated to pkg/core/redact (DSN passwords,
//     IDENTIFIED BY '…', PASSWORD=…).
//   - user/account identities — MySQL usernames, account hosts, and IPs are
//     replaced with stable aliases (user_1, host_1) so the model can still reason
//     about distinct accounts without learning real identities.
//
// Schema/table/column names and query literal values are intentionally preserved
// (they improve advice quality and were excluded from redaction by design).
//
// A Firewall is single-use per assembly pass and is not safe for concurrent use.
type Firewall struct {
	userAliases map[string]string
	hostAliases map[string]string
	nUser       int
	nHost       int
	masked      int
	cats        map[string]struct{}
}

// NewFirewall returns an empty firewall with fresh alias tables.
func NewFirewall() *Firewall {
	return &Firewall{
		userAliases: map[string]string{},
		hostAliases: map[string]string{},
		cats:        map[string]struct{}{},
	}
}

// AliasUser maps a MySQL/dbctl username to a stable placeholder. The wildcard "%"
// and empty strings pass through unchanged (they carry no identity).
func (f *Firewall) AliasUser(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "%" {
		return name
	}
	if a, ok := f.userAliases[name]; ok {
		return a
	}
	f.nUser++
	a := fmt.Sprintf("user_%d", f.nUser)
	f.userAliases[name] = a
	f.note("identity")
	return a
}

// AliasHost maps an account host or IP to a stable placeholder.
func (f *Firewall) AliasHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" || host == "%" {
		return host
	}
	if a, ok := f.hostAliases[host]; ok {
		return a
	}
	f.nHost++
	a := fmt.Sprintf("host_%d", f.nHost)
	f.hostAliases[host] = a
	f.note("identity")
	return a
}

// Scrub cleans an arbitrary free-text string: it masks credentials, then aliases
// any embedded account identities ('user'@'host') and bare IPs. Use it for every
// model-bound string (recommendation messages, query samples, metric blobs).
func (f *Firewall) Scrub(s string) string {
	if s == "" {
		return s
	}

	cleaned := redact.String(s)
	if cleaned != s {
		f.note("credential")
	}

	cleaned = reAccount.ReplaceAllStringFunc(cleaned, func(m string) string {
		sub := reAccount.FindStringSubmatch(m)
		return "'" + f.AliasUser(sub[1]) + "'@'" + f.AliasHost(sub[2]) + "'"
	})

	cleaned = reIPv4.ReplaceAllStringFunc(cleaned, func(ip string) string {
		return f.AliasHost(ip)
	})

	cleaned = reIPv6.ReplaceAllStringFunc(cleaned, func(ip string) string {
		return f.AliasHost(ip)
	})

	return cleaned
}

// Restore replaces aliases in the model's reply with the original identities so
// the authorized dbctl user reads real names. This runs locally AFTER the LLM
// call — nothing extra ever leaves the process. Longer aliases are restored
// first so "user_12" is never corrupted by the "user_1" replacement.
func (f *Firewall) Restore(s string) string {
	if s == "" || (len(f.userAliases) == 0 && len(f.hostAliases) == 0) {
		return s
	}

	type pair struct{ alias, original string }
	pairs := make([]pair, 0, len(f.userAliases)+len(f.hostAliases))
	for orig, alias := range f.userAliases {
		pairs = append(pairs, pair{alias, orig})
	}
	for orig, alias := range f.hostAliases {
		pairs = append(pairs, pair{alias, orig})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if len(pairs[i].alias) != len(pairs[j].alias) {
			return len(pairs[i].alias) > len(pairs[j].alias)
		}
		return pairs[i].alias < pairs[j].alias
	})

	for _, p := range pairs {
		s = strings.ReplaceAll(s, p.alias, p.original)
	}
	return s
}

// Report returns the masking summary for this pass.
func (f *Firewall) Report() RedactionReport {
	cats := make([]string, 0, len(f.cats))
	for c := range f.cats {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	return RedactionReport{Masked: f.masked, Categories: cats}
}

func (f *Firewall) note(cat string) {
	f.masked++
	f.cats[cat] = struct{}{}
}
