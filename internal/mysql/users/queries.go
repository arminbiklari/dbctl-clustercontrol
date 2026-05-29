package users

import "fmt"

const (
	// QueryShowGrants returns all GRANT statements for a user.
	QueryShowGrantsFmt = `SHOW GRANTS FOR '%s'@'%s'`

	// QueryShowUsers lists all MySQL accounts.
	QueryShowUsers = `SELECT User, Host, account_locked, password_expired
		FROM mysql.user
		ORDER BY User, Host`

	// QueryShowUserPrivileges returns privilege summary from information_schema.
	QueryShowUserPrivileges = `SELECT GRANTEE, PRIVILEGE_TYPE, IS_GRANTABLE
		FROM information_schema.USER_PRIVILEGES`

	// QuerySelectCurrentUser returns the current connected user.
	QuerySelectCurrentUser = `SELECT CURRENT_USER()`

	// QueryDropUser removes a MySQL user account.
	QueryDropUserFmt = `DROP USER IF EXISTS '%s'@'%s'`

	// QueryFlushPrivileges reloads the grant tables.
	QueryFlushPrivileges = `FLUSH PRIVILEGES`
)

// BuildCreateUser returns a CREATE USER statement.
// password is the plaintext password — treat the result as sensitive.
func BuildCreateUser(username, host string, password []byte) string {
	return fmt.Sprintf(
		`CREATE USER IF NOT EXISTS '%s'@'%s' IDENTIFIED BY '%s'`,
		escapeSQL(username), escapeSQL(host), escapeSQL(string(password)),
	)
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

// escapeSQL escapes single quotes in SQL string values.
func escapeSQL(s string) string {
	result := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			result = append(result, '\'', '\'')
		} else {
			result = append(result, s[i])
		}
	}
	return string(result)
}

// escapeDBObj escapes a database or table identifier.
// Passes through * and wraps others in backticks.
func escapeDBObj(s string) string {
	if s == "*" {
		return "*"
	}
	return fmt.Sprintf("`%s`", s)
}
