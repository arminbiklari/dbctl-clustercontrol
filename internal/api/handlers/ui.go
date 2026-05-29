package handlers

import (
	"net/http"

	"github.com/wallex/dbctl/web"
)

// UIHandler serves the embedded web control panel for all non-API routes.
func UIHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		web.ServeUI(w, r)
	}
}
