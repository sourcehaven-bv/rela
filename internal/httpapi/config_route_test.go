package httpapi

import "net/http"

// handleV1Config serves the API part of `/api/v1/_config` the way the UI's
// route does, so the tests of that part need no UI.
func (h *schemaHandler) handleV1Config(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	writeV1JSON(w, http.StatusOK, h.configWire(r, h.schema()))
}
