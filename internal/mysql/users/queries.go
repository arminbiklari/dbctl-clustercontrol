package users

import (
	"fmt"
	"regexp"
	"strings"
)

// privilegeRe matches a single MySQL privilege token. Privilege names are
// keywords (letters and spaces only, e.g. "SELECT", "CREATE TEMPORARY TABLES")
// and cannot be quoted, so they must be allowlisted rather than escaped to
// prevent injection through the GRANT/REVOKE privilege list (CWE-89).
var privilegeRe = regexp.MustCompile(`^[A-Za-z ]+$`)

// ValidatePrivilege returns an error if p is not a syntactically valid MySQL
// privilege keyword.
func ValidatePrivilege(p string) error {
	if strings.TrimSpace(p) == "" || !privilegeRe.MatchString(p) {
		return fmt.Errorf("invalid privilege %q: must contain only letters and spaces", p)
	}
	return nil
}

// ValidatePrivileges validates every privilege in the list.
func ValidatePrivileges(privs []string) error {
	for _, p := range privs {
		if err := ValidatePrivilege(p); err != nil {
			return err
		}
	}
	return nil
}

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.$@-]+$`)
	hostRe     = regexp.MustCompile(`^[A-Za-z0-9_.:%-/]+$`)
)

// ValidateUserHost validates a MySQL account username and host. Identifiers are
// escaped before use, but rejecting malformed input up front is defense in
// depth and avoids surprising GRANT/DROP targets (CWE-20).
func ValidateUserHost(username, host string) error {
	if username == "" || len(username) > 32 || !usernameRe.MatchString(username) {
		return fmt.Errorf("invalid username %q", username)
	}
	if host == "" || len(host) > 255 || !hostRe.MatchString(host) {
		return fmt.Errorf("invalid host %q", host)
	}
	return nil
}

const (
	// QueryShowGrants returns all GRANT statements for a user.
	QueryShowGrantsFmt = `SHOW GRANTS FOR '%s'@'%s'`

	// QueryShowUsers lists all MySQL accounts with resource limits.
	QueryShowUsers = `SELECT User, Host, account_locked, password_expired, max_user_connections
		FROM mysql.user
		ORDER BY User, Host`

	// QueryShowUserPrivileges returns privilege summary from information_schema.
	QueryShowUserPrivileges = `SELECT GRANTEE, PRIVILEGE_TYPE, IS_GRANTABLE
		FROM information_schema.USER_PRIVILEGES`

	// QuerySelectCurrentUser returns the current connected user.
	QuerySelectCurrentUser = `SELECT CURRENT_USER()`

	// QueryDropUserFmt removes a MySQL user account. Callers MUST pass
	// escapeSQL-escaped username/host (see BuildDropUser).
	QueryDropUserFmt = `DROP USER IF EXISTS '%s'@'%s'`

	// QueryFlushPrivileges reloads the grant tables.
	QueryFlushPrivileges = `FLUSH PRIVILEGES`
)

// BuildCreateUser returns a CREATE USER statement.
// password is the plaintext password — treat the result as sensitive.
func BuildCreateUser(username, host string, password []byte) string {
	return BuildCreateUserFull(username, host, password, 0)
}

// BuildCreateUserFull returns a CREATE USER statement with optional MAX_USER_CONNECTIONS.
// maxConn=0 omits the WITH clause (unlimited).
func BuildCreateUserFull(username, host string, password []byte, maxConn int) string {
	base := fmt.Sprintf(
		`CREATE USER IF NOT EXISTS '%s'@'%s' IDENTIFIED BY '%s'`,
		escapeSQL(username), escapeSQL(host), escapeSQL(string(password)),
	)
	if maxConn > 0 {
		return fmt.Sprintf("%s WITH MAX_USER_CONNECTIONS %d", base, maxConn)
	}
	return base
}

// BuildLockUnlockUser returns ALTER USER ... ACCOUNT LOCK/UNLOCK.
func BuildLockUnlockUser(username, host string, lock bool) string {
	action := "UNLOCK"
	if lock {
		action = "LOCK"
	}
	return fmt.Sprintf(`ALTER USER '%s'@'%s' ACCOUNT %s`, escapeSQL(username), escapeSQL(host), action)
}

// BuildSetMaxConnections returns ALTER USER ... WITH MAX_USER_CONNECTIONS N.
func BuildSetMaxConnections(username, host string, maxConn int) string {
	return fmt.Sprintf(`ALTER USER '%s'@'%s' WITH MAX_USER_CONNECTIONS %d`,
		escapeSQL(username), escapeSQL(host), maxConn)
}

// BuildRenameUser returns RENAME USER 'old'@'oldHost' TO 'new'@'newHost'.
func BuildRenameUser(oldUser, oldHost, newUser, newHost string) string {
	return fmt.Sprintf(`RENAME USER '%s'@'%s' TO '%s'@'%s'`,
		escapeSQL(oldUser), escapeSQL(oldHost), escapeSQL(newUser), escapeSQL(newHost))
}

// BuildDropUser returns a DROP USER statement with escaped identifiers.
func BuildDropUser(username, host string) string {
	return fmt.Sprintf(QueryDropUserFmt, escapeSQL(username), escapeSQL(host))
}

// BuildGrant returns a GRANT statement for the given privileges on a db.table.
func BuildGrant(privileges []string, db, table, username, host string) string {
	privList := ""
	for i, p := range privileges {
		if i > 0 {
			privList += ", "
		}
		privList += p
	}
	return fmt.Sprintf(
		`GRANT %s ON %s.%s TO '%s'@'%s'`,
		privList,
		escapeDBObj(db), escapeDBObj(table),
		escapeSQL(username), escapeSQL(host),
	)
}

// BuildRevoke returns a REVOKE statement.
func BuildRevoke(privileges []string, db, table, username, host string) string {
	privList := ""
	for i, p := range privileges {
		if i > 0 {
			privList += ", "
		}
		privList += p
	}
	return fmt.Sprintf(
		`REVOKE %s ON %s.%s FROM '%s'@'%s'`,
		privList,
		escapeDBObj(db), escapeDBObj(table),
		escapeSQL(username), escapeSQL(host),
	)
}

// BuildAlterUserPassword returns an ALTER USER ... IDENTIFIED BY statement.
func BuildAlterUserPassword(username, host string, password []byte) string {
	return fmt.Sprintf(
		`ALTER USER '%s'@'%s' IDENTIFIED BY '%s'`,
		escapeSQL(username), escapeSQL(host), escapeSQL(string(password)),
	)
}

// escapeSQL escapes a value destined for a single-quoted MySQL string literal.
// It handles backslash (MySQL's default escape character), single quotes, and
// NUL/newline control bytes — escaping only single quotes leaves a backslash
// injection path open (CWE-89). Inputs should still be validated by the caller.
func escapeSQL(s string) string {
	result := make([]byte, 0, len(s)+8)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			result = append(result, '\'', '\'')
		case '\\':
			result = append(result, '\\', '\\')
		case 0:
			result = append(result, '\\', '0')
		case '\n':
			result = append(result, '\\', 'n')
		case '\r':
			result = append(result, '\\', 'r')
		case 0x1a:
			result = append(result, '\\', 'Z')
		default:
			result = append(result, s[i])
		}
	}
	return string(result)
}

// escapeDBObj escapes a database or table identifier. Backtick-quoted
// identifiers must have embedded backticks doubled, otherwise a value like
// "a`; DROP" would break out of the quoting (CWE-89). "*" passes through.
func escapeDBObj(s string) string {
	if s == "*" {
		return "*"
	}
	return "`" + strings.ReplaceAll(s, "`", "``") + "`"
}
