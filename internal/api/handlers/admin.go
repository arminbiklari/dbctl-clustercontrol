package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// ClusterAdminHandler handles cluster CRUD endpoints (POST/PUT/DELETE).
type ClusterAdminHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	vault   *vaultpkg.Client
	log     *logger.Logger
}

func NewClusterAdminHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	vc *vaultpkg.Client,
	log *logger.Logger,
) *ClusterAdminHandler {
	return &ClusterAdminHandler{repo: repo, factory: factory, creds: creds, vault: vc, log: log}
}

// ── Cluster CRUD ─────────────────────────────────────────────────────────────

type createClusterRequest struct {
	Name            string `json:"name"`
	InstanceName    string `json:"instance_name"`
	MySQLPort       int    `json:"mysql_port"`
	ReplicationUser string `json:"replication_user"`
	ManagementUser  string `json:"management_user"`
	MonitorUser     string `json:"monitor_user"`
	CredBackend     string `json:"cred_backend"` // "store" | "vault_db_engine"
	VaultDBReplRole string `json:"vault_db_repl_role"`
	VaultDBMgmtRole string `json:"vault_db_mgmt_role"`
}

// CreateCluster creates a new cluster record.
// POST /api/v1/clusters
func (h *ClusterAdminHandler) CreateCluster(w http.ResponseWriter, r *http.Request) {
	var req createClusterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if req.Name == "" {
		respondError(w, http.StatusBadRequest, "name is required")
		return
	}

	backend := store.CredBackend(req.CredBackend)
	if backend == "" {
		backend = store.CredBackendStore
	}
	if backend != store.CredBackendStore && backend != store.CredBackendVaultDB {
		respondError(w, http.StatusBadRequest, "cred_backend must be 'store' or 'vault_db_engine'")
		return
	}
	if backend == store.CredBackendVaultDB && req.VaultDBReplRole == "" {
		respondError(w, http.StatusBadRequest, "vault_db_repl_role is required when cred_backend is vault_db_engine")
		return
	}

	c, err := h.repo.Create(r.Context(), &store.CreateClusterInput{
		Name:            req.Name,
		InstanceName:    req.InstanceName,
		MySQLPort:       req.MySQLPort,
		ReplicationUser: req.ReplicationUser,
		ManagementUser:  req.ManagementUser,
		MonitorUser:     req.MonitorUser,
		CredBackend:     backend,
		VaultDBReplRole: req.VaultDBReplRole,
		VaultDBMgmtRole: req.VaultDBMgmtRole,
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "create cluster: "+err.Error())
		return
	}
	h.log.Info().Str("cluster", c.Name).Str("backend", string(backend)).Msg("cluster created")
	respondCreated(w, c)
}

type updateClusterRequest struct {
	InstanceName    *string `json:"instance_name,omitempty"`
	MySQLPort       *int    `json:"mysql_port,omitempty"`
	ReplicationUser *string `json:"replication_user,omitempty"`
	ManagementUser  *string `json:"management_user,omitempty"`
	MonitorUser     *string `json:"monitor_user,omitempty"`
	CredBackend     *string `json:"cred_backend,omitempty"`
	VaultDBReplRole *string `json:"vault_db_repl_role,omitempty"`
	VaultDBMgmtRole *string `json:"vault_db_mgmt_role,omitempty"`
}

// UpdateCluster updates cluster metadata.
// PUT /api/v1/clusters/{cluster}
func (h *ClusterAdminHandler) UpdateCluster(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	var req updateClusterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	in := &store.UpdateClusterInput{
		InstanceName:    req.InstanceName,
		MySQLPort:       req.MySQLPort,
		ReplicationUser: req.ReplicationUser,
		ManagementUser:  req.ManagementUser,
		MonitorUser:     req.MonitorUser,
		VaultDBReplRole: req.VaultDBReplRole,
		VaultDBMgmtRole: req.VaultDBMgmtRole,
	}
	if req.CredBackend != nil {
		b := store.CredBackend(*req.CredBackend)
		in.CredBackend = &b
	}

	c, err := h.repo.Update(r.Context(), name, in)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
			return
		}
		respondError(w, http.StatusInternalServerError, "update cluster: "+err.Error())
		return
	}
	h.log.Info().Str("cluster", name).Msg("cluster updated")
	respondOK(w, c)
}

// DeleteCluster deletes a cluster and all its nodes.
// DELETE /api/v1/clusters/{cluster}
func (h *ClusterAdminHandler) DeleteCluster(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	if err := h.repo.Delete(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
			return
		}
		respondError(w, http.StatusInternalServerError, "delete cluster: "+err.Error())
		return
	}
	h.log.Info().Str("cluster", name).Msg("cluster deleted")
	w.WriteHeader(http.StatusNoContent)
}

// ── Node CRUD ─────────────────────────────────────────────────────────────────

type nodeInputRequest struct {
	Hostname             string `json:"hostname"`
	Host                 string `json:"host"`
	Port                 int    `json:"port"`
	SSHPort              int    `json:"ssh_port"`
	ProxySQLReaderWeight int    `json:"proxysql_reader_weight"`
	IsBackupNode         bool   `json:"is_backup_node"`
	IsDataNode           bool   `json:"is_data_node"`
}

// AddNode adds a node to a cluster.
// POST /api/v1/clusters/{cluster}/nodes
func (h *ClusterAdminHandler) AddNode(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
		return
	}

	var req nodeInputRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if req.Hostname == "" || req.Host == "" {
		respondError(w, http.StatusBadRequest, "hostname and host are required")
		return
	}

	n, err := h.repo.AddNode(r.Context(), c.ID, &store.NodeInput{
		Hostname:             req.Hostname,
		Host:                 req.Host,
		Port:                 req.Port,
		SSHPort:              req.SSHPort,
		ProxySQLReaderWeight: req.ProxySQLReaderWeight,
		IsBackupNode:         req.IsBackupNode,
		IsDataNode:           req.IsDataNode,
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "add node: "+err.Error())
		return
	}
	h.log.Info().Str("cluster", clusterName).Str("node", req.Hostname).Msg("node added")
	respondCreated(w, n)
}

// UpdateNode updates an existing node.
// PUT /api/v1/clusters/{cluster}/nodes/{hostname}
func (h *ClusterAdminHandler) UpdateNode(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
		return
	}

	var req nodeInputRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	n, err := h.repo.UpdateNode(r.Context(), c.ID, hostname, &store.NodeInput{
		Hostname:             hostname,
		Host:                 req.Host,
		Port:                 req.Port,
		SSHPort:              req.SSHPort,
		ProxySQLReaderWeight: req.ProxySQLReaderWeight,
		IsBackupNode:         req.IsBackupNode,
		IsDataNode:           req.IsDataNode,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "node not found: "+hostname)
			return
		}
		respondError(w, http.StatusInternalServerError, "update node: "+err.Error())
		return
	}
	respondOK(w, n)
}

// DeleteNode removes a node from a cluster.
// DELETE /api/v1/clusters/{cluster}/nodes/{hostname}
func (h *ClusterAdminHandler) DeleteNode(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
		return
	}

	if err := h.repo.DeleteNode(r.Context(), c.ID, hostname); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "node not found: "+hostname)
			return
		}
		respondError(w, http.StatusInternalServerError, "delete node: "+err.Error())
		return
	}
	h.log.Info().Str("cluster", clusterName).Str("node", hostname).Msg("node deleted")
	w.WriteHeader(http.StatusNoContent)
}

// ── Credentials ───────────────────────────────────────────────────────────────

type setCredentialsRequest struct {
	CredBackend string `json:"cred_backend"` // "store" | "vault_db_engine"
	// *string: nil = don't change; "" = set to empty (passwordless MySQL)
	ReplicationPassword *string `json:"replication_password,omitempty"`
	ManagementPassword  *string `json:"management_password,omitempty"`
	MonitorPassword     *string `json:"monitor_password,omitempty"`
	VaultDBReplRole     string  `json:"vault_db_repl_role,omitempty"`
	VaultDBMgmtRole     string  `json:"vault_db_mgmt_role,omitempty"`
}

// SetCredentials configures how a cluster's MySQL credentials are sourced.
// PUT /api/v1/clusters/{cluster}/credentials
func (h *ClusterAdminHandler) SetCredentials(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")

	var req setCredentialsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	backend := store.CredBackend(req.CredBackend)
	if backend == "" {
		backend = store.CredBackendStore
	}

	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
		return
	}

	// Update backend choice and vault roles
	credPtr := backend
	replRolePtr := req.VaultDBReplRole
	mgmtRolePtr := req.VaultDBMgmtRole
	if _, err := h.repo.Update(r.Context(), clusterName, &store.UpdateClusterInput{
		CredBackend:     &credPtr,
		VaultDBReplRole: &replRolePtr,
		VaultDBMgmtRole: &mgmtRolePtr,
	}); err != nil {
		respondError(w, http.StatusInternalServerError, "update cluster: "+err.Error())
		return
	}

	// Re-fetch with updated values
	c, err = h.repo.Get(r.Context(), clusterName)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// For store backend: encrypt and persist passwords.
	// We store even empty passwords so passwordless MySQL (local dev) works.
	// The caller signals "don't change" by omitting the field from the JSON body
	// entirely; an explicit empty string means "set password to empty".
	if backend == store.CredBackendStore {
		if req.ReplicationPassword != nil {
			replPwd := []byte(*req.ReplicationPassword)
			if err := h.creds.SetReplicationPassword(r.Context(), c, replPwd); err != nil {
				credentials.ZeroBytes(replPwd)
				respondError(w, http.StatusInternalServerError, "store replication password: "+err.Error())
				return
			}
			credentials.ZeroBytes(replPwd)
		}
		if req.ManagementPassword != nil {
			mgmtPwd := []byte(*req.ManagementPassword)
			if err := h.creds.SetManagementPassword(r.Context(), c, mgmtPwd); err != nil {
				credentials.ZeroBytes(mgmtPwd)
				respondError(w, http.StatusInternalServerError, "store management password: "+err.Error())
				return
			}
			credentials.ZeroBytes(mgmtPwd)
		}
		if req.MonitorPassword != nil {
			monPwd := []byte(*req.MonitorPassword)
			if err := h.creds.SetMonitorPassword(r.Context(), c, monPwd); err != nil {
				credentials.ZeroBytes(monPwd)
				respondError(w, http.StatusInternalServerError, "store monitor password: "+err.Error())
				return
			}
			credentials.ZeroBytes(monPwd)
		}
	}

	h.log.Info().Str("cluster", clusterName).Str("backend", string(backend)).Msg("credentials configured")
	respondOK(w, map[string]string{
		"cluster":      clusterName,
		"cred_backend": string(backend),
		"message":      "credentials configured",
	})
}

// TestCredentials resolves credentials and performs a MySQL ping on the first node.
// GET /api/v1/clusters/{cluster}/credentials/test
func (h *ClusterAdminHandler) TestCredentials(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
		return
	}

	if len(c.Nodes) == 0 {
		respondError(w, http.StatusUnprocessableEntity, "cluster has no nodes — add at least one node first")
		return
	}

	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondOK(w, map[string]interface{}{
			"cluster": clusterName,
			"backend": string(c.CredBackend),
			"status":  "credential_error",
			"error":   err.Error(),
		})
		return
	}
	defer credentials.ZeroBytes(replPwd)

	node := c.Nodes[0]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, replUser, replPwd)
	if err != nil {
		respondOK(w, map[string]interface{}{
			"cluster": clusterName,
			"backend": string(c.CredBackend),
			"node":    node.Hostname,
			"status":  "connection_failed",
			"error":   err.Error(),
		})
		return
	}
	defer client.Close()

	respondOK(w, map[string]interface{}{
		"cluster": clusterName,
		"backend": string(c.CredBackend),
		"node":    node.Hostname,
		"user":    replUser,
		"status":  "ok",
	})
}

// ── Admin Status ──────────────────────────────────────────────────────────────

// AdminStatusHandler handles GET /api/v1/admin/status
type AdminStatusHandler struct {
	pool interface {
		Ping(ctx context.Context) error
	}
	vault *vaultpkg.Client
	log   *logger.Logger
}

func NewAdminStatusHandler(pool interface {
	Ping(ctx context.Context) error
}, vc *vaultpkg.Client, log *logger.Logger) *AdminStatusHandler {
	return &AdminStatusHandler{pool: pool, vault: vc, log: log}
}

type adminStatus struct {
	DB    string `json:"db"`
	Vault string `json:"vault"`
}

func (h *AdminStatusHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	dbStatus := "ok"
	if h.pool != nil {
		if err := h.pool.Ping(ctx); err != nil {
			dbStatus = "error: " + err.Error()
		}
	} else {
		dbStatus = "not configured"
	}

	vaultStatus := "disabled"
	if vaultpkg.IsConfigured(h.vault) {
		if err := h.vault.Ping(ctx); err != nil {
			vaultStatus = "error: " + err.Error()
		} else {
			vaultStatus = "ok"
		}
	}

	respondOK(w, adminStatus{DB: dbStatus, Vault: vaultStatus})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (h *ClusterAdminHandler) clusterOrError(w http.ResponseWriter, r *http.Request, name string) (*store.Cluster, error) {
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
		} else {
			respondError(w, http.StatusInternalServerError, err.Error())
		}
		return nil, err
	}
	return c, nil
}
