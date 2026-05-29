package handlers

import (
	"net/http"
	"strconv"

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

type auditEntry struct {
	ID     string      `json:"id"`
	Timestamp string      `json:"timestamp"`
	User   string      `json:"user"`
	Action string      `json:"action"`
	Cluster string      `json:"cluster"`
	Node   string      `json:"node,omitempty"`
	Details map[string]interface{} `json:"details,omitempty"`
	Result string      `json:"result"`
	Error  string      `json:"error,omitempty"`
}

// ListAuditLog returns audit log entries
func (h *AuditHandler) ListAuditLog(w http.ResponseWriter, r *http.Request) {
	// Parse query parameters
	cluster := r.URL.Query().Get("cluster")
	actionType := r.URL.Query().Get("action_type")
	limit := 100
	offset := 0

	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 1000 {
			limit = parsed
		}
	}

	if o := r.URL.Query().Get("offset"); o != "" {
		if parsed, err := strconv.Atoi(o); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	// Get audit entries
	entries := h.auditLog.List(cluster, actionType, limit, offset)

	respondOK(w, entries)
}
