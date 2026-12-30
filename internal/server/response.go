package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

// wantsJSON reports whether the request asks for the JSON representation of
// a route that serves both HTML and JSON. Browser navigation sends
// text/html first and keeps the page; API clients — including the typed
// frontend client, which sets Accept: application/json explicitly — receive
// JSON. A missing or empty Accept header means HTML.
func wantsJSON(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

// writeJSON serializes payload as a JSON response with the given status. An
// empty list must never be nil so JSON consumers always see an array.
func ensureNonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// writeJSON serializes payload as a JSON response with the given status.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Println("Error encoding JSON response:", err)
	}
}

// writeJSONError writes the API's JSON error contract: {"error": message}.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// render executes a named template from the server's embedded template set.
func (h *restaurantHandler) render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.templates.ExecuteTemplate(w, name, data); err != nil {
		log.Println("Error rendering template:", err)
	}
}
