package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/users"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// UserHandler handles /api/v1/clusters/{cluster}/users/* endpoints.
// All operations use the management (admin) user credentials.
type UserHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewUserHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *UserHandler {
	return &UserHandler{repo: repo, factory: factory, creds: creds, log: log}
}

func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.monitorClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	accounts, err := users.NewManager(client).ListAccounts(ctx)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("list users failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, accounts)
}

func (h *UserHandler) Grants(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.monitorClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	username := chi.URLParam(r, "username")
	host := r.URL.Query().Get("host")
	if host == "" {
		host = "%"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	grants, err := users.NewManager(client).ShowGrants(ctx, username, host)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("show grants failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, grants)
}

type createUserRequest struct {
	Username           string                `json:"username"`
	Host               string                `json:"host"`
	Password           string                `json:"password"`
	Privileges         []users.PrivilegeSpec `json:"privileges"`
	MaxUserConnections int                   `json:"max_user_connections"`
}

func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	var req createUserRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Password == "" {
		respondError(w, http.StatusBadRequest, "username, host, and password are required")
		return
	}
	if err := validateUsername(req.Username); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateMySQLHost(req.Host); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	enrichAuditCtx(r, "target_username", req.Username)
	enrichAuditCtx(r, "host", req.Host)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).CreateUser(ctx, users.CreateUserRequest{
		Username:           req.Username,
		Host:               req.Host,
		Password:           []byte(req.Password),
		Privileges:         req.Privileges,
		MaxUserConnections: req.MaxUserConnections,
	}); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("create user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.log.Info().Str("cluster", clusterName).Str("user", req.Username+"@"+req.Host).Msg("user created")
	respondCreated(w, map[string]string{"message": "user created", "username": req.Username, "host": req.Host})
}

func (h *UserHandler) Drop(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	username := chi.URLParam(r, "username")
	host := r.URL.Query().Get("host")
	if host == "" {
		host = "%"
	}
	enrichAuditCtx(r, "target_username", username)
	enrichAuditCtx(r, "host", host)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).DropUser(ctx, username, host); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("drop user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.log.Info().Str("cluster", clusterName).Str("user", username+"@"+host).Msg("user dropped")
	respondOK(w, map[string]string{"message": "user dropped"})
}

type grantRequest struct {
	Host       string                `json:"host"`
	Privileges []users.PrivilegeSpec `json:"privileges"`
}

func (h *UserHandler) Grant(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	username := chi.URLParam(r, "username")
	var req grantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Host == "" {
		req.Host = "%"
	}
	enrichAuditCtx(r, "target_username", username)
	enrichAuditCtx(r, "host", req.Host)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).GrantPrivileges(ctx, username, req.Host, req.Privileges); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("grant failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "privileges granted"})
}

func (h *UserHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	username := chi.URLParam(r, "username")
	var req grantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Host == "" {
		req.Host = "%"
	}
	enrichAuditCtx(r, "target_username", username)
	enrichAuditCtx(r, "host", req.Host)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).RevokePrivileges(ctx, username, req.Host, req.Privileges); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("revoke failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "privileges revoked"})
}

// ChangePassword changes the password for a user.
func (h *UserHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	username := chi.URLParam(r, "username")

	type changePassRequest struct {
		Host        string `json:"host"`
		NewPassword string `json:"new_password"`
	}
	var req changePassRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	if req.Host == "" {
		req.Host = "%"
	}

	if req.NewPassword == "" {
		respondError(w, http.StatusBadRequest, "new_password is required")
		return
	}
	enrichAuditCtx(r, "target_username", username)
	enrichAuditCtx(r, "host", req.Host)

	client, _, err := h.mgmtClient(r)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("mgmt client error")
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	newPwd := []byte(req.NewPassword)
	if err := users.NewManager(client).ChangePassword(ctx, username, req.Host, newPwd); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Str("user", username).Msg("change password failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondOK(w, map[string]string{"message": "password changed successfully"})
}

// LockUser locks or unlocks a MySQL user account.
func (h *UserHandler) LockUser(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	username := chi.URLParam(r, "username")
	type lockReq struct {
		Host string `json:"host"`
		Lock bool   `json:"lock"`
	}
	var req lockReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Host == "" {
		req.Host = "%"
	}
	enrichAuditCtx(r, "target_username", username)
	enrichAuditCtx(r, "host", req.Host)
	enrichAuditCtx(r, "locked", req.Lock)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).LockUser(ctx, username, req.Host, req.Lock); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("lock user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	action := "unlocked"
	if req.Lock {
		action = "locked"
	}
	h.log.Info().Str("cluster", clusterName).Str("user", username+"@"+req.Host).Str("action", action).Msg("user lock changed")
	respondOK(w, map[string]string{"message": "user " + action})
}

// SetResourceLimits updates per-user resource limits (currently max_user_connections).
func (h *UserHandler) SetResourceLimits(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	username := chi.URLParam(r, "username")
	type limitsReq struct {
		Host               string `json:"host"`
		MaxUserConnections int    `json:"max_user_connections"`
	}
	var req limitsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Host == "" {
		req.Host = "%"
	}
	enrichAuditCtx(r, "target_username", username)
	enrichAuditCtx(r, "host", req.Host)
	enrichAuditCtx(r, "max_user_connections", req.MaxUserConnections)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).SetResourceLimits(ctx, username, req.Host, req.MaxUserConnections); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("set resource limits failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "resource limits updated"})
}

// RenameUser renames a MySQL user (username, host, or both). Existing grants are preserved.
func (h *UserHandler) RenameUser(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		h.respondMgmtErr(w, err)
		return
	}
	defer client.Close()

	oldUsername := chi.URLParam(r, "username")
	type renameReq struct {
		Host        string `json:"host"`
		NewUsername string `json:"new_username"`
		NewHost     string `json:"new_host"`
	}
	var req renameReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Host == "" {
		req.Host = "%"
	}
	if req.NewHost == "" {
		req.NewHost = req.Host
	}
	if req.NewUsername == "" {
		req.NewUsername = oldUsername
	}
	enrichAuditCtx(r, "target_username", oldUsername)
	enrichAuditCtx(r, "host", req.Host)
	enrichAuditCtx(r, "new_username", req.NewUsername)
	enrichAuditCtx(r, "new_host", req.NewHost)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := users.NewManager(client).RenameUser(ctx, oldUsername, req.Host, req.NewUsername, req.NewHost); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("rename user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.log.Info().Str("cluster", clusterName).
		Str("from", oldUsername+"@"+req.Host).
		Str("to", req.NewUsername+"@"+req.NewHost).
		Msg("user renamed")
	respondOK(w, map[string]string{
		"message":      "user renamed",
		"new_username": req.NewUsername,
		"new_host":     req.NewHost,
	})
}

// respondMgmtErr maps a mgmtClient error to the right HTTP status: 403 when DB
// superuser credentials are missing, 502 otherwise.
func (h *UserHandler) respondMgmtErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errSuperuserRequired) {
		respondError(w, http.StatusForbidden, errSuperuserRequired.Error())
		return
	}
	respondInternal(w, h.log, http.StatusBadGateway, "unable to connect to cluster node", err)
}

// mgmtClient opens a connection to the cluster writer node using on-demand DB
// superuser credentials supplied via X-DB-Username / X-DB-Password headers.
// Write operations require these; there is no fallback to the stored management
// user. Returns errSuperuserRequired when the headers are absent.
func (h *UserHandler) mgmtClient(r *http.Request) (*mysqlclient.NodeClient, string, error) {
	name := chi.URLParam(r, "cluster")
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, name, fmt.Errorf("cluster not found: %s", name)
		}
		return nil, name, err
	}

	// Require live DB superuser credentials; no fallback to the stored management
	// password for write operations. Callers map errSuperuserRequired to 403.
	mgmtUser, mgmtPwd, ok := superuserCreds(r)
	if !ok {
		return nil, name, errSuperuserRequired
	}
	defer credentials.ZeroBytes(mgmtPwd)

	node := writerNodeForStore(c)
	if node == nil {
		return nil, name, fmt.Errorf("no nodes in cluster %s", name)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client, connErr := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, mgmtUser, mgmtPwd)
	if connErr != nil {
		return nil, name, fmt.Errorf("connecting to %s as management user: %w", node.Hostname, connErr)
	}
	return client, name, nil
}

func (h *UserHandler) monitorClient(r *http.Request) (*mysqlclient.NodeClient, string, error) {
	name := chi.URLParam(r, "cluster")
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, name, fmt.Errorf("cluster not found: %s", name)
		}
		return nil, name, err
	}

	monUser, monPwd, err := h.creds.GetMonitorPassword(r.Context(), c)
	if err != nil {
		return nil, name, fmt.Errorf("monitor credential error: %w", err)
	}
	defer credentials.ZeroBytes(monPwd)

	node := writerNodeForStore(c)
	if node == nil {
		return nil, name, fmt.Errorf("no nodes in cluster %s", name)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client, connErr := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, monUser, monPwd)
	if connErr != nil {
		return nil, name, fmt.Errorf("connecting to %s as monitor user: %w", node.Hostname, connErr)
	}
	return client, name, nil
}

// writerNodeForStore returns the designated writer node (lowest ProxySQLReaderWeight).
func writerNodeForStore(c *store.Cluster) *store.Node {
	var target *store.Node
	for _, n := range c.Nodes {
		if target == nil || n.ProxySQLReaderWeight < target.ProxySQLReaderWeight {
			target = n
		}
	}
	return target
}
