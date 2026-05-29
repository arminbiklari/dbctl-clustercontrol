package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/users"
)

// UserHandler handles /api/v1/clusters/{cluster}/users/* endpoints.
// All operations use the management (admin) user, not the replication user.
type UserHandler struct {
	clusters inventory.ClusterMap
	factory  *mysqlclient.NodeClientFactory
	log      *logger.Logger
	mgmtUser string
	mgmtPwd  []byte
}

func NewUserHandler(
	clusters inventory.ClusterMap,
	factory *mysqlclient.NodeClientFactory,
	mgmtUser string,
	mgmtPwd []byte,
	log *logger.Logger,
) *UserHandler {
	return &UserHandler{
		clusters: clusters,
		factory:  factory,
		log:      log,
		mgmtUser: mgmtUser,
		mgmtPwd:  mgmtPwd,
	}
}

func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		respondError(w, http.StatusBadGateway, err.Error())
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
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		respondError(w, http.StatusBadGateway, err.Error())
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
	Username   string               `json:"username"`
	Host       string               `json:"host"`
	Password   string               `json:"password"`
	Privileges []users.PrivilegeSpec `json:"privileges"`
}

func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		respondError(w, http.StatusBadGateway, err.Error())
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

	if err := users.NewManager(client).CreateUser(ctx, users.CreateUserRequest{
		Username:   req.Username,
		Host:       req.Host,
		Password:   []byte(req.Password),
		Privileges: req.Privileges,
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
		respondError(w, http.StatusBadGateway, err.Error())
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

	if err := users.NewManager(client).DropUser(ctx, username, host); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("drop user failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.log.Info().Str("cluster", clusterName).Str("user", username+"@"+host).Msg("user dropped")
	respondOK(w, map[string]string{"message": "user dropped"})
}

type grantRequest struct {
	Host       string               `json:"host"`
	Privileges []users.PrivilegeSpec `json:"privileges"`
}

func (h *UserHandler) Grant(w http.ResponseWriter, r *http.Request) {
	client, clusterName, err := h.mgmtClient(r)
	if err != nil {
		respondError(w, http.StatusBadGateway, err.Error())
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
		respondError(w, http.StatusBadGateway, err.Error())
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

	if err := users.NewManager(client).RevokePrivileges(ctx, username, req.Host, req.Privileges); err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("revoke failed")
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"message": "privileges revoked"})
}

// mgmtClient opens a connection to the cluster writer node using management user credentials.
func (h *UserHandler) mgmtClient(r *http.Request) (*mysqlclient.NodeClient, string, error) {
	if h.mgmtUser == "" {
		return nil, "", fmt.Errorf("management user not configured (set mysql.management_user in config.yaml)")
	}
	if len(h.mgmtPwd) == 0 {
		return nil, "", fmt.Errorf("management password not set (export DBCTL_MANAGEMENT_PASSWORD)")
	}

	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		return nil, name, fmt.Errorf("cluster not found: %s", name)
	}

	node := writerNodeFor(c)
	if node == nil {
		return nil, name, fmt.Errorf("no nodes in cluster %s", name)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, node, h.mgmtUser, h.mgmtPwd)
	if err != nil {
		return nil, name, fmt.Errorf("connecting to %s as management user: %w", node.Hostname, err)
	}
	return client, name, nil
}

// writerNodeFor returns the designated writer node (lowest _proxysql_reader_weight).
func writerNodeFor(c *inventory.Cluster) *inventory.Node {
	var target *inventory.Node
	for _, n := range c.Nodes {
		if target == nil || n.ProxySQLReaderWeight < target.ProxySQLReaderWeight {
			target = n
		}
	}
	return target
}
