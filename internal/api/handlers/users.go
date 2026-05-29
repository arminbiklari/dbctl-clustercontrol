package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	"github.com/wallex/dbctl/internal/logger"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
	"github.com/wallex/dbctl/internal/mysql/users"
)

// UserHandler handles /api/v1/clusters/{cluster}/users/* endpoints.
type UserHandler struct {
	clusters inventory.ClusterMap
	creds    credentials.Provider
	factory  *mysqlclient.NodeClientFactory
	log      *logger.Logger
}

func NewUserHandler(
	clusters inventory.ClusterMap,
	creds credentials.Provider,
	factory *mysqlclient.NodeClientFactory,
	log *logger.Logger,
) *UserHandler {
	return &UserHandler{clusters: clusters, creds: creds, factory: factory, log: log}
}

// List returns all MySQL user accounts on the cluster master node.
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.masterClient(r)
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
		return
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	mgr := users.NewManager(client)
	accounts, err := mgr.ListAccounts(ctx)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("list users failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, accounts)
}

// Grants returns SHOW GRANTS output for a specific user.
func (h *UserHandler) Grants(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.masterClient(r)
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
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

	mgr := users.NewManager(client)
	grants, err := mgr.ShowGrants(ctx, username, host)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("show grants failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, grants)
}

type createUserRequest struct {
	Username   string              `json:"username"`
	Host       string              `json:"host"`
	Password   string              `json:"password"` // sent over HTTPS only
	Privileges []users.PrivilegeSpec `json:"privileges"`
}

// Create creates a new MySQL user.
func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.masterClient(r)
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
		return
	}
	defer client.Close()

	var req createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Username == "" || req.Host == "" || req.Password == "" {
		respondError(w, http.StatusBadRequest, "username, host, and password are required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	mgr := users.NewManager(client)
	createReq := users.CreateUserRequest{
		Username:   req.Username,
		Host:       req.Host,
		Password:   []byte(req.Password),
		Privileges: req.Privileges,
	}
	if err := mgr.CreateUser(ctx, createReq); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("create user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondCreated(w, map[string]string{"message": "user created", "username": req.Username})
}

// Drop removes a MySQL user.
func (h *UserHandler) Drop(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.masterClient(r)
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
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

	mgr := users.NewManager(client)
	if err := mgr.DropUser(ctx, username, host); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("drop user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "user dropped"})
}

type grantRequest struct {
	Host       string              `json:"host"`
	Privileges []users.PrivilegeSpec `json:"privileges"`
}

// Grant applies additional privileges to an existing user.
func (h *UserHandler) Grant(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.masterClient(r)
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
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

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	mgr := users.NewManager(client)
	if err := mgr.GrantPrivileges(ctx, username, req.Host, req.Privileges); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("grant failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "privileges granted"})
}

// Revoke removes privileges from an existing user.
func (h *UserHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.masterClient(r)
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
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

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	mgr := users.NewManager(client)
	if err := mgr.RevokePrivileges(ctx, username, req.Host, req.Privileges); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("revoke failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "privileges revoked"})
}

// masterClient finds the first reachable node for a cluster and returns a client.
// In a real cluster the master can be detected dynamically; here we use the
// lowest-reader-weight node (designated writer in ProxySQL) as the starting point.
func (h *UserHandler) masterClient(r *http.Request) (*mysqlclient.NodeClient, string, error) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		return nil, "", fmt.Errorf("cluster not found: %s", name)
	}

	// Find designated writer node (lowest _proxysql_reader_weight).
	var targetNode *inventory.Node
	for _, n := range c.Nodes {
		if targetNode == nil || n.ProxySQLReaderWeight < targetNode.ProxySQLReaderWeight {
			targetNode = n
		}
	}
	if targetNode == nil {
		return nil, name, fmt.Errorf("no nodes in cluster %s", name)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, targetNode, c.ReplicationUser, c.ReplicationPasswordVault)
	if err != nil {
		return nil, name, err
	}
	return client, name, nil
}
