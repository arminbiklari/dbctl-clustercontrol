package handlers

import (
	"errors"
	"net/http"
)

// errSuperuserRequired is returned/written when a MySQL write operation is
// attempted without on-demand DB superuser credentials. Write handlers never
// fall back to the stored management (SUPER) password: every write must carry a
// live, admin-supplied MySQL credential so a stolen panel token alone cannot
// mutate cluster state.
var errSuperuserRequired = errors.New(
	"DB superuser credentials required for write operations (provide X-DB-Username and X-DB-Password headers)",
)

// superuserCreds extracts on-demand DB superuser credentials from request headers.
func superuserCreds(r *http.Request) (user string, pwd []byte, ok bool) {
	user = r.Header.Get("X-DB-Username")
	pwd = []byte(r.Header.Get("X-DB-Password"))
	ok = user != "" && len(pwd) > 0
	return
}

// requireSuperuser extracts on-demand DB superuser credentials, writing a 403
// response and returning ok=false when they are absent. There is no fallback to
// the stored management credential — write operations demand a live credential.
func requireSuperuser(w http.ResponseWriter, r *http.Request) (user string, pwd []byte, ok bool) {
	user, pwd, ok = superuserCreds(r)
	if !ok {
		respondError(w, http.StatusForbidden, errSuperuserRequired.Error())
	}
	return
}
