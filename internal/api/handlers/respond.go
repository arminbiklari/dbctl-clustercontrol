package handlers

import (
	"encoding/json"
	"net/http"
)

type apiError struct {
	Error string `json:"error"`
}

func respondJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

func respondError(w http.ResponseWriter, status int, msg string) {
	respondJSON(w, status, apiError{Error: msg})
}

func respondOK(w http.ResponseWriter, v any) {
	respondJSON(w, http.StatusOK, v)
}

func respondCreated(w http.ResponseWriter, v any) {
	respondJSON(w, http.StatusCreated, v)
}

func respondAccepted(w http.ResponseWriter, v any) {
	respondJSON(w, http.StatusAccepted, v)
}
