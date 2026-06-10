package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeVerifier is a stub TokenVerifier: it accepts exactly one token string and
// returns the configured claims.
type fakeVerifier struct {
	token    string
	role     string
	clusters []string
	subject  string
}

func (f fakeVerifier) VerifyAccessToken(tok string) (string, []string, string, error) {
	if tok != f.token {
		return "", nil, "", errInvalidTestToken
	}
	return f.role, f.clusters, f.subject, nil
}

var errInvalidTestToken = http.ErrNoCookie // any non-nil error

func TestAuthenticatorRejectsBadKey(t *testing.T) {
	h := Authenticator("correct-key", "", nil, nil)(okHandler())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters", nil)
	req.Header.Set("X-API-Key", "wrong-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad key, got %d", rec.Code)
	}
}

func TestAuthenticatorInjectsAdminForAPIKey(t *testing.T) {
	var gotUser *User
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUser(r)
		w.WriteHeader(http.StatusOK)
	})
	h := Authenticator("correct-key", "", nil, nil)(next)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/clusters", nil)
	req.Header.Set("X-API-Key", "correct-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid key, got %d", rec.Code)
	}
	if gotUser == nil || gotUser.Role != RoleAdmin {
		t.Fatalf("expected admin user, got %+v", gotUser)
	}
	if len(gotUser.Clusters) != 1 || gotUser.Clusters[0] != ClusterWildcard {
		t.Errorf("expected wildcard cluster access, got %v", gotUser.Clusters)
	}
}

func TestAuthenticatorScopesAPIKeyRole(t *testing.T) {
	var gotUser *User
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUser(r)
		w.WriteHeader(http.StatusOK)
	})
	// A monitoring key scoped to viewer on a single cluster.
	h := Authenticator("correct-key", RoleViewer, []string{"prod"}, nil)(next)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters/prod/status", nil)
	req.Header.Set("X-API-Key", "correct-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid scoped key, got %d", rec.Code)
	}
	if gotUser == nil || gotUser.Role != RoleViewer {
		t.Fatalf("expected viewer role from scoped key, got %+v", gotUser)
	}
	if len(gotUser.Clusters) != 1 || gotUser.Clusters[0] != "prod" {
		t.Errorf("expected cluster scope [prod], got %v", gotUser.Clusters)
	}
}

func TestAuthenticatorAcceptsBearerJWT(t *testing.T) {
	var gotUser *User
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUser(r)
		w.WriteHeader(http.StatusOK)
	})
	v := fakeVerifier{token: "good.jwt.token", role: "dba", clusters: []string{"prod"}, subject: "alice"}
	h := Authenticator("correct-key", "", nil, v)(next)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/clusters/prod/nodes/db1/query", nil)
	req.Header.Set("Authorization", "Bearer good.jwt.token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid JWT, got %d", rec.Code)
	}
	if gotUser == nil || gotUser.Username != "alice" || gotUser.Role != RoleDBA {
		t.Fatalf("unexpected user from JWT claims: %+v", gotUser)
	}
}

func TestAuthenticatorRejectsBadBearerJWT(t *testing.T) {
	v := fakeVerifier{token: "good.jwt.token"}
	h := Authenticator("correct-key", "", nil, v)(okHandler())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters", nil)
	req.Header.Set("Authorization", "Bearer forged.jwt.token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged JWT, got %d", rec.Code)
	}
}

func TestAuthenticatorAllowsPublicPaths(t *testing.T) {
	h := Authenticator("correct-key", "", nil, nil)(okHandler())
	for _, p := range []string{"/", "/api/v1/health", "/api/v1/auth/login", "/assets/app.js"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("expected public path %q to bypass auth, got %d", p, rec.Code)
		}
	}
}

func TestRBACForbidsInsufficientRole(t *testing.T) {
	next := okHandler()
	h := RBACMiddleware(RoleAdmin)(next)

	// Viewer attempting an admin-gated route → 403.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/clusters", nil)
	req = WithUser(req, &User{Username: "v", Role: RoleViewer, Clusters: []string{ClusterWildcard}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on admin route, got %d", rec.Code)
	}
}
