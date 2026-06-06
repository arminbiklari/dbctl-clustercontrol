package handlers

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
)

// AuditHandler handles /api/v1/audit/* endpoints
type AuditHandler struct {
	auditLog *audit.Logger
	log      *logger.Logger
}

func NewAuditHandler(auditLog *audit.Logger, log *logger.Logger) *AuditHandler {
	return &AuditHandler{
		auditLog: auditLog,
		log:      log,
	}
}

type auditListResponse struct {
	Entries []auditEntry `json:"entries"`
	Total   int          `json:"total"`
	Page    int          `json:"page"`
	PerPage int          `json:"per_page"`
}

type auditEntry struct {
	ID         string                 `json:"id"`
	Timestamp  string                 `json:"timestamp"`
	User       string                 `json:"user"`
	IPAddress  string                 `json:"ip_address"`
	HTTPMethod string                 `json:"http_method"`
	APIPath    string                 `json:"api_path"`
	Action     string                 `json:"action"`
	Cluster    string                 `json:"cluster"`
	Node       string                 `json:"node,omitempty"`
	Details    map[string]interface{} `json:"details,omitempty"`
	Result     string                 `json:"result"`
	Error      string                 `json:"error,omitempty"`
	StatusCode int                    `json:"status_code"`
	DurationMS int64                  `json:"duration_ms"`
	RequestID  string                 `json:"request_id"`
}

// ListAuditLog returns paginated, filtered audit log entries.
// Admin role required. Supports ?export=csv for full CSV download.
func (h *AuditHandler) ListAuditLog(w http.ResponseWriter, r *http.Request) {
	u := apimiddleware.GetUser(r)
	if u == nil || u.Role != apimiddleware.RoleAdmin {
		respondError(w, http.StatusForbidden, "admin access required")
		return
	}

	q := r.URL.Query()

	page := 1
	perPage := 50

	if p := q.Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	if pp := q.Get("per_page"); pp != "" {
		if v, err := strconv.Atoi(pp); err == nil && v > 0 && v <= 500 {
			perPage = v
		}
	}

	// Legacy limit/offset support.
	if l := q.Get("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil && v > 0 && v <= 500 {
			perPage = v
		}
	}
	if o := q.Get("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil && v >= 0 {
			page = v/perPage + 1
		}
	}

	filters := audit.ListFilters{
		Cluster:   q.Get("cluster"),
		Action:    q.Get("action_type"),
		Username:  q.Get("username"),
		Result:    q.Get("result"),
		IPAddress: q.Get("ip"),
		Limit:     perPage,
		Offset:    (page - 1) * perPage,
	}

	if s := q.Get("since"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			filters.Since = &t
		}
	}
	if u := q.Get("until"); u != "" {
		if t, err := time.Parse(time.RFC3339, u); err == nil {
			filters.Until = &t
		}
	}

	entries, total, err := h.auditLog.List(filters)
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "audit query failed", err)
		return
	}

	// CSV export.
	if q.Get("export") == "csv" {
		h.exportCSV(w, entries)
		return
	}

	resp := auditListResponse{
		Entries: make([]auditEntry, 0, len(entries)),
		Total:   total,
		Page:    page,
		PerPage: perPage,
	}
	for _, e := range entries {
		resp.Entries = append(resp.Entries, toAuditEntry(e))
	}
	respondOK(w, resp)
}

func (h *AuditHandler) exportCSV(w http.ResponseWriter, entries []audit.Entry) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf(
		`attachment; filename="audit-%s.csv"`, time.Now().Format("2006-01-02")))

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"id", "timestamp", "user", "ip_address", "http_method", "api_path",
		"action", "cluster", "node", "result", "error", "status_code", "duration_ms", "request_id",
	})
	for _, e := range entries {
		_ = cw.Write([]string{
			e.ID,
			e.Timestamp.Format(time.RFC3339),
			e.Username,
			e.IPAddress,
			e.HTTPMethod,
			e.APIPath,
			e.Action,
			e.Cluster,
			e.Node,
			e.Result,
			e.Error,
			strconv.Itoa(e.StatusCode),
			strconv.FormatInt(e.DurationMS, 10),
			e.RequestID,
		})
	}
	cw.Flush()
}

func toAuditEntry(e audit.Entry) auditEntry {
	return auditEntry{
		ID:         e.ID,
		Timestamp:  e.Timestamp.Format(time.RFC3339),
		User:       e.Username,
		IPAddress:  e.IPAddress,
		HTTPMethod: e.HTTPMethod,
		APIPath:    e.APIPath,
		Action:     e.Action,
		Cluster:    e.Cluster,
		Node:       e.Node,
		Details:    e.Details,
		Result:     e.Result,
		Error:      e.Error,
		StatusCode: e.StatusCode,
		DurationMS: e.DurationMS,
		RequestID:  e.RequestID,
	}
}
