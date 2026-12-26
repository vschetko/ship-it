package httpapi

import (
	"encoding/json"
	"net/http"

	oapi "github.com/vschetko/ship-it/server/internal/api"
)

// writeProblem writes an RFC 9457 problem (spec 0005 item 10). detail and field are left
// out when empty. detail never holds request data beyond the field's name.
func writeProblem(w http.ResponseWriter, status int, detail, field string) {
	p := oapi.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status}
	if detail != "" {
		p.Detail = &detail
	}
	if field != "" {
		p.Field = &field
	}
	sendProblem(w, p)
}

// writeInvalidPipeline refuses a run whose pipeline breaks the level's rules, with the same
// errors the validate endpoint gives (spec 0006 item 10).
func writeInvalidPipeline(w http.ResponseWriter, errs []oapi.PipelineError) {
	status := http.StatusUnprocessableEntity
	detail, field := "the pipeline breaks the level's rules", "pipeline"
	sendProblem(w, oapi.Problem{
		Type: "about:blank", Title: http.StatusText(status), Status: status,
		Detail: &detail, Field: &field, Errors: &errs,
	})
}

func sendProblem(w http.ResponseWriter, p oapi.Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
