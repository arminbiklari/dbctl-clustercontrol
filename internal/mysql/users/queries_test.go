package users

import "testing"

func TestEscapeSQLEscapesBackslashAndQuote(t *testing.T) {
	cases := map[string]string{
		`o'brien`:    `o''brien`,    // single quote doubled
		`a\b`:        `a\\b`,        // backslash doubled
		`a\' OR 1=1`: `a\\'' OR 1=1`, // combined backslash + quote
		"line\nbreak": `line\nbreak`, // newline neutralized
	}
	for in, want := range cases {
		if got := escapeSQL(in); got != want {
			t.Errorf("escapeSQL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEscapeDBObjDoublesBacktick(t *testing.T) {
	if got := escapeDBObj("a`b"); got != "`a``b`" {
		t.Errorf("escapeDBObj backtick escaping = %q", got)
	}
	if got := escapeDBObj("*"); got != "*" {
		t.Errorf("escapeDBObj(*) = %q, want *", got)
	}
	if got := escapeDBObj("mydb"); got != "`mydb`" {
		t.Errorf("escapeDBObj(mydb) = %q, want `mydb`", got)
	}
}

func TestValidatePrivilege(t *testing.T) {
	valid := []string{"SELECT", "ALL PRIVILEGES", "CREATE TEMPORARY TABLES"}
	for _, p := range valid {
		if err := ValidatePrivilege(p); err != nil {
			t.Errorf("ValidatePrivilege(%q) unexpected error: %v", p, err)
		}
	}
	invalid := []string{"SELECT; DROP USER x", "SELECT, INSERT", "ALL`", "", "GRANT--"}
	for _, p := range invalid {
		if err := ValidatePrivilege(p); err == nil {
			t.Errorf("ValidatePrivilege(%q) expected error, got nil", p)
		}
	}
}

func TestValidateUserHost(t *testing.T) {
	ok := [][2]string{{"app_user", "%"}, {"repl", "10.0.0.1"}, {"svc.acct", "db.internal"}}
	for _, c := range ok {
		if err := ValidateUserHost(c[0], c[1]); err != nil {
			t.Errorf("ValidateUserHost(%q,%q) unexpected error: %v", c[0], c[1], err)
		}
	}
	bad := [][2]string{
		{"x'; DROP USER y; --", "%"}, // injection in username
		{"user", "%'; DROP"},         // injection in host
		{"", "%"},                    // empty username
		{"user", ""},                 // empty host
		{string(make([]byte, 33)), "%"}, // over length
	}
	for _, c := range bad {
		if err := ValidateUserHost(c[0], c[1]); err == nil {
			t.Errorf("ValidateUserHost(%q,%q) expected error, got nil", c[0], c[1])
		}
	}
}

func TestBuildDropUserEscapes(t *testing.T) {
	// An injection attempt in the username must be neutralized by escaping.
	got := BuildDropUser("x'; DROP DATABASE prod; --", "%")
	want := `DROP USER IF EXISTS 'x''; DROP DATABASE prod; --'@'%'`
	if got != want {
		t.Errorf("BuildDropUser = %q, want %q", got, want)
	}
}
