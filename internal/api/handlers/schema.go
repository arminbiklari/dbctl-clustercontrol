package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// scanRowsToMaps reads every row into a column-name→string map. SHOW
// statements return different column sets across MySQL and MariaDB versions
// (e.g. MariaDB's SHOW TABLE STATUS adds Max_index_length/Temporary, and
// SHOW INDEX exposes Ignored instead of MySQL's Visible). Scanning by name
// instead of by fixed position keeps the handler robust to those differences.
func scanRowsToMaps(rows *sql.Rows) ([]map[string]string, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]string
	for rows.Next() {
		raw := make([]sql.RawBytes, len(cols))
		dest := make([]any, len(cols))
		for i := range raw {
			dest[i] = &raw[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		// raw is reused on the next iteration, so copy values into the map now.
		m := make(map[string]string, len(cols))
		for i, c := range cols {
			if raw[i] != nil {
				m[c] = string(raw[i])
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// parseInt64 returns the parsed integer, or 0 when the value is empty/NULL.
func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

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
	Name          string  `json:"name"`
	Engine        string  `json:"engine"`
	RowCount      int64   `json:"row_count"`
	AvgRowLength  int64   `json:"avg_row_length"`
	DataLengthMB  float64 `json:"data_length_mb"`
	IndexLengthMB float64 `json:"index_length_mb"`
	FreeLengthMB  float64 `json:"free_length_mb"`
	Collation     string  `json:"collation"`
	Comment       string  `json:"comment"`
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
	Table string `json:"table"`
	DDL   string `json:"ddl"`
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
		if apimiddleware.IsSchemaAllowed(r, name) {
			schemas = append(schemas, SchemaInfo{Name: name})
		}
	}

	respondOK(w, schemas)
}

// ListTables returns table statistics for a database.
func (h *SchemaHandler) ListTables(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")

	if !apimiddleware.IsSchemaAllowed(r, db) {
		respondError(w, http.StatusForbidden, "access to this schema is not allowed")
		return
	}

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

	rowMaps, err := scanRowsToMaps(rows)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "scan error: "+err.Error())
		return
	}

	tables := make([]TableStat, 0, len(rowMaps))
	for _, m := range rowMaps {
		tables = append(tables, TableStat{
			Name:          m["Name"],
			Engine:        m["Engine"],
			Collation:     m["Collation"],
			Comment:       m["Comment"],
			RowCount:      parseInt64(m["Rows"]),
			AvgRowLength:  parseInt64(m["Avg_row_length"]),
			DataLengthMB:  float64(parseInt64(m["Data_length"])) / (1024 * 1024),
			IndexLengthMB: float64(parseInt64(m["Index_length"])) / (1024 * 1024),
			FreeLengthMB:  float64(parseInt64(m["Data_free"])) / (1024 * 1024),
		})
	}

	respondOK(w, tables)
}

// GetIndexes returns indexes for a table.
func (h *SchemaHandler) GetIndexes(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")
	table := chi.URLParam(r, "table")

	if !apimiddleware.IsSchemaAllowed(r, db) {
		respondError(w, http.StatusForbidden, "access to this schema is not allowed")
		return
	}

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

	rowMaps, err := scanRowsToMaps(rows)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "scan error: "+err.Error())
		return
	}

	indexes := make([]IndexInfo, 0, len(rowMaps))
	for _, m := range rowMaps {
		idx := IndexInfo{
			Table:       m["Table"],
			NonUnique:   int(parseInt64(m["Non_unique"])),
			KeyName:     m["Key_name"],
			SeqInIndex:  int(parseInt64(m["Seq_in_index"])),
			ColumnName:  m["Column_name"],
			Collation:   m["Collation"],
			Cardinality: parseInt64(m["Cardinality"]),
			IndexType:   m["Index_type"],
			Comment:     m["Comment"],
		}
		// MySQL 8 exposes a Visible column; MariaDB does not (an index is
		// always usable unless explicitly IGNORED), so default to "YES".
		if v, ok := m["Visible"]; ok {
			idx.Visible = v
		} else if ig, ok := m["Ignored"]; ok {
			if ig == "YES" {
				idx.Visible = "NO"
			} else {
				idx.Visible = "YES"
			}
		} else {
			idx.Visible = "YES"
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

	if !apimiddleware.IsSchemaAllowed(r, db) {
		respondError(w, http.StatusForbidden, "access to this schema is not allowed")
		return
	}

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

// ptrInt64 returns a pointer to the parsed integer, or nil when the value is empty/NULL.
func ptrInt64(s string) *int64 {
	if s == "" {
		return nil
	}
	n := parseInt64(s)
	return &n
}

// ptrStr returns a pointer to s, or nil when empty.
func ptrStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// SnapshotTables captures current SHOW TABLE STATUS metrics for every table in a
// database and persists them to PostgreSQL for growth-trend analysis.
func (h *SchemaHandler) SnapshotTables(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")

	if !apimiddleware.IsSchemaAllowed(r, db) {
		respondError(w, http.StatusForbidden, "access to this schema is not allowed")
		return
	}

	c, targetNode, ok := h.resolveNode(w, r, clusterName, hostname)
	if !ok {
		return
	}

	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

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

	rowMaps, err := scanRowsToMaps(rows)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "scan error: "+err.Error())
		return
	}

	now := time.Now()
	snaps := make([]*store.TableStatSnapshot, 0, len(rowMaps))
	for _, m := range rowMaps {
		snaps = append(snaps, &store.TableStatSnapshot{
			ClusterName:   clusterName,
			NodeHostname:  hostname,
			SchemaName:    db,
			TableName:     m["Name"],
			CapturedAt:    now,
			Engine:        ptrStr(m["Engine"]),
			RowCount:      ptrInt64(m["Rows"]),
			AvgRowLength:  ptrInt64(m["Avg_row_length"]),
			DataLength:    ptrInt64(m["Data_length"]),
			IndexLength:   ptrInt64(m["Index_length"]),
			DataFree:      ptrInt64(m["Data_free"]),
			AutoIncrement: ptrInt64(m["Auto_increment"]),
		})
	}

	if err := h.repo.InsertTableStatSnapshots(ctx, snaps); err != nil {
		respondError(w, http.StatusInternalServerError, "persist error: "+err.Error())
		return
	}

	respondOK(w, map[string]interface{}{
		"snapshots_recorded": len(snaps),
		"timestamp":          now,
	})
}

// GetTableHistory returns persisted table-stat snapshots for trend analysis.
// Query params: ?table= (optional, all tables if empty) and ?days= (default 7).
func (h *SchemaHandler) GetTableHistory(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	db := chi.URLParam(r, "db")

	if !apimiddleware.IsSchemaAllowed(r, db) {
		respondError(w, http.StatusForbidden, "access to this schema is not allowed")
		return
	}

	if _, _, ok := h.resolveNode(w, r, clusterName, hostname); !ok {
		return
	}

	table := r.URL.Query().Get("table")
	days := 7
	if d := r.URL.Query().Get("days"); d != "" {
		if n, err := strconv.Atoi(d); err == nil && n > 0 {
			days = n
		}
	}
	since := time.Now().AddDate(0, 0, -days)

	snaps, err := h.repo.ListTableStatSnapshots(r.Context(), clusterName, hostname, db, table, since)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if snaps == nil {
		snaps = []*store.TableStatSnapshot{}
	}
	respondOK(w, snaps)
}

// resolveNode looks up the cluster and the named node, writing the appropriate
// error response and returning ok=false on failure.
func (h *SchemaHandler) resolveNode(w http.ResponseWriter, r *http.Request, clusterName, hostname string) (*store.Cluster, *store.Node, bool) {
	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return nil, nil, false
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return nil, nil, false
	}
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			return c, n, true
		}
	}
	respondError(w, http.StatusNotFound, "node not found")
	return nil, nil, false
}
