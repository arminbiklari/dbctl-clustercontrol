package ai

import (
	"strings"
	"testing"
)

func TestFirewallScrubsCredentials(t *testing.T) {
	fw := NewFirewall()
	cases := []string{
		"mysql://app:s3cr3t@db.internal:3306/orders",
		"CREATE USER 'x'@'10.0.0.1' IDENTIFIED BY 'hunter2'",
		`SET PASSWORD="topsecret"`,
	}
	for _, in := range cases {
		out := fw.Scrub(in)
		for _, leak := range []string{"s3cr3t", "hunter2", "topsecret"} {
			if strings.Contains(out, leak) {
				t.Errorf("secret leaked: %q -> %q", in, out)
			}
		}
	}
	if r := fw.Report(); r.Masked == 0 {
		t.Error("expected non-zero redaction report")
	}
}

func TestFirewallAliasesIdentities(t *testing.T) {
	fw := NewFirewall()
	out := fw.Scrub("account 'reporting'@'192.168.1.50' has SUPER")
	if strings.Contains(out, "reporting") {
		t.Errorf("username leaked: %q", out)
	}
	if strings.Contains(out, "192.168.1.50") {
		t.Errorf("host IP leaked: %q", out)
	}
	if !strings.Contains(out, "user_1") || !strings.Contains(out, "host_1") {
		t.Errorf("expected aliases in output: %q", out)
	}
	// Stable alias: the same identity maps to the same placeholder.
	out2 := fw.Scrub("'reporting'@'192.168.1.50' again")
	if !strings.Contains(out2, "user_1") || !strings.Contains(out2, "host_1") {
		t.Errorf("aliases not stable across calls: %q", out2)
	}
}

func TestFirewallPreservesSchemaAndLiterals(t *testing.T) {
	fw := NewFirewall()
	in := "SELECT * FROM orders.line_items WHERE customer_id = 4815162342"
	out := fw.Scrub(in)
	if out != in {
		t.Errorf("schema/table/literals must be preserved, got %q", out)
	}
	if fw.Report().Masked != 0 {
		t.Error("nothing should have been masked")
	}
}

func TestFirewallAliasesIPv6(t *testing.T) {
	fw := NewFirewall()
	cases := []string{
		"connect from 2001:db8:85a3:0:0:8a2e:370:7334 refused",
		"replica at fe80::1ff:fe23:4567:890a lagging",
	}
	for _, in := range cases {
		out := fw.Scrub(in)
		if strings.Contains(out, "2001:db8") || strings.Contains(out, "fe80::") {
			t.Errorf("IPv6 leaked: %q -> %q", in, out)
		}
		if !strings.Contains(out, "host_") {
			t.Errorf("expected host alias in output: %q", out)
		}
	}
	// PostgreSQL-style casts must NOT be treated as IPv6.
	cast := "SELECT created_at::text FROM orders"
	if got := fw.Scrub(cast); got != cast {
		t.Errorf("SQL cast mangled: %q -> %q", cast, got)
	}
}

func TestFirewallRestoreRoundTrip(t *testing.T) {
	fw := NewFirewall()
	fw.Scrub("'reporting'@'192.168.1.50' and 'app_rw'@'10.0.0.9'")

	// Model reply references aliases; Restore maps them back for the reader.
	reply := "Drop SUPER from user_1; restrict user_2 to host_2 only."
	restored := fw.Restore(reply)
	for _, want := range []string{"reporting", "app_rw", "10.0.0.9"} {
		if !strings.Contains(restored, want) {
			t.Errorf("Restore missing %q: %q", want, restored)
		}
	}
	if strings.Contains(restored, "user_1") || strings.Contains(restored, "host_2") {
		t.Errorf("aliases left in restored text: %q", restored)
	}
}

func TestFirewallRestoreLongestAliasFirst(t *testing.T) {
	fw := NewFirewall()
	// Create 12 user aliases so user_1 and user_12 coexist.
	for i := 0; i < 12; i++ {
		fw.AliasUser(strings.Repeat("u", i+1))
	}
	restored := fw.Restore("user_12 then user_1")
	if !strings.Contains(restored, strings.Repeat("u", 12)) {
		t.Errorf("user_12 corrupted by user_1 replacement: %q", restored)
	}
	if !strings.Contains(restored, " then u") {
		t.Errorf("user_1 not restored: %q", restored)
	}
}

func TestAliasUserWildcardPassthrough(t *testing.T) {
	fw := NewFirewall()
	if got := fw.AliasUser("%"); got != "%" {
		t.Errorf("wildcard should pass through, got %q", got)
	}
	if got := fw.AliasUser(""); got != "" {
		t.Errorf("empty should pass through, got %q", got)
	}
}
