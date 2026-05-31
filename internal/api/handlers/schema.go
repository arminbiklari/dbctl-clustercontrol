package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// SchemaHandler handles schema browsing endpoints.
type SchemaHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewSchemaHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *SchemaHandler {
	return &SchemaHandler{repo: repo, factory: factory, creds: creds, log: log}
}

type SchemaInfo struct {
	Name string `json:"name"`
}

type TableStat struct {
	Name          string `json:"name"`
	Engine        string `json:"engine"`
	RowCount      int64  `json:"row_count"`
	AvgRowLength  int64  `json:"avg_row_length"`
	DataLengthMB  float64 `json:"data_length_mb"`
	IndexLengthMB float64 `json:"index_length_mb"`
	FreeLengthMB  float64 `json:"free_length_mb"`
	Collation     string `json:"collation"`
	Comment       string `json:"comment"`
}

type IndexInfo struct {
	Table       string `json:"table"`
	NonUnique   int    `json:"non_unique"`
	KeyName     string `json:"key_name"`
	SeqInIndex  int    `json:"seq_in_index"`
	ColumnName  string `json:"column_name"`
	Collation   string `json:"collation"`
	Cardinality int64  `json:"cardinality"`
	IndexType   string `json:"index_type"`
	Comment     string `json:"comment"`
	Visible     string `json:"visible"`
}

type TableDDL struct {
	Table  string `json:"table"`
	DDL    string `json:"ddl"`
}

// ListSchemas returns list of databases excluding system databases.
func (h *SchemaHandler) ListSchemas(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	// Get credentials
	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Connect to node
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connection error: "+err.Error())
		return
	}
	defer client.Close()

	rows, err := client.QueryContext(ctx, queries.ShowDatabases)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	var schemas []SchemaInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}
		schemas = append(schemas, SchemaInfo{Name: name})
	}

	respondOK(w, schemas)
}

// ListTables returns table statistics for a database.
func (h *SchemaHandler) ListTables(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	// Get credentials
	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Connect to node
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connection error: "+err.Error())
		return
	}
	defer client.Close()

	rows, err := client.QueryContext(ctx, queries.BuildShowTableStatus(db))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	tables := make([]TableStat, 0)
	for rows.Next() {
		var t TableStat
		var rowCount, avgRowLength, dataLength, indexLength, dataFree, autoIncrement, checksum sql.NullInt64
		var engine, rowFormat, collation, createOptions, comment, unused1, unused2 sql.NullString
		var createTime, updateTime, checkTime sql.NullTime

		if err := rows.Scan(&t.Name, &engine, &rowFormat, &rowCount, &avgRowLength, &dataLength, &indexLength, &dataFree, &autoIncrement, &createTime, &updateTime, &checkTime, &collation, &checksum, &createOptions, &comment, &unused1, &unused2); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}

		if engine.Valid {
			t.Engine = engine.String
		}
		if collation.Valid {
			t.Collation = collation.String
		}
		if comment.Valid {
			t.Comment = comment.String
		}
		if rowCount.Valid {
			t.RowCount = rowCount.Int64
		}
		if avgRowLength.Valid {
			t.AvgRowLength = avgRowLength.Int64
		}
		if dataLength.Valid {
			t.DataLengthMB = float64(dataLength.Int64) / (1024 * 1024)
		}
		if indexLength.Valid {
			t.IndexLengthMB = float64(indexLength.Int64) / (1024 * 1024)
		}
		if dataFree.Valid {
			t.FreeLengthMB = float64(dataFree.Int64) / (1024 * 1024)
		}

		tables = append(tables, t)
	}

	respondOK(w, tables)
}

// GetIndexes returns indexes for a table.
func (h *SchemaHandler) GetIndexes(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")
	table := chi.URLParam(r, "table")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	// Get credentials
	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Connect to node
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connection error: "+err.Error())
		return
	}
	defer client.Close()

	rows, err := client.QueryContext(ctx, queries.BuildShowIndexFrom(db, table))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	var indexes []IndexInfo
	for rows.Next() {
		var idx IndexInfo
		var cardinality sql.NullInt64
		var collation sql.NullString

		if err := rows.Scan(&idx.Table, &idx.NonUnique, &idx.KeyName, &idx.SeqInIndex, &idx.ColumnName, &collation, &cardinality, nil, &idx.IndexType, &idx.Comment, &idx.Visible); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}

		if cardinality.Valid {
			idx.Cardinality = cardinality.Int64
		}
		if collation.Valid {
			idx.Collation = collation.String
		}

		indexes = append(indexes, idx)
	}

	respondOK(w, indexes)
}

// GetTableDDL returns the CREATE TABLE statement for a table.
func (h *SchemaHandler) GetTableDDL(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")
	table := chi.URLParam(r, "table")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	// Get credentials
	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Connect to node
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connection error: "+err.Error())
		return
	}
	defer client.Close()

	var tableName sql.NullString
	var ddl sql.NullString
	err = client.QueryRowContext(ctx, queries.BuildShowCreateTable(db, table)).Scan(&tableName, &ddl)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}

	respondOK(w, TableDDL{
		Table: table,
		DDL:   ddl.String,
	})
}
