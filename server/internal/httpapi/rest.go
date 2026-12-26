package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"

	oapi "github.com/vschetko/ship-it/server/internal/api"
	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/pipeline"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// maxBodyBytes caps a POST body (spec 0005 item 9).
const maxBodyBytes = 16 << 10

// Limits from api/openapi.yaml, checked by validateStartRun.
var (
	levelIDRule     = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	maxBlocks       = 7
	maxEdges        = 64
	maxEdgeNodeName = 16
)

// rest implements oapi.ServerInterface.
type rest struct {
	levels []oapi.Level // built once, from public fields only
	byID   map[string]oapi.Level
	rules  map[string]sim.Level // for the validator; never written to a response
	reg    *game.Registry
}

// publicLevel builds a level's API view from its public fields only (spec 0005 item 7):
// new tuning fields can't leak, because nothing copies them.
func publicLevel(f level.File) oapi.Level {
	l := f.Level
	out := oapi.Level{
		Id: l.Name, Name: l.Name, Brief: l.Brief, RunMinutes: l.RunMinutes, Runners: l.Runners,
		AvailableBlocks: []oapi.BlockKind{}, RequiredBlocks: []oapi.BlockKind{}, Blocks: []oapi.Block{},
	}
	for _, b := range l.Available {
		out.AvailableBlocks = append(out.AvailableBlocks, oapi.BlockKind(b))
		spec := l.Blocks[b]
		out.Blocks = append(out.Blocks, oapi.Block{Kind: oapi.BlockKind(b), Minutes: spec.Minutes, Runners: spec.Runners})
	}
	for _, b := range l.Required {
		out.RequiredBlocks = append(out.RequiredBlocks, oapi.BlockKind(b))
	}
	return out
}

func newREST(files []level.File, reg *game.Registry) *rest {
	r := &rest{levels: []oapi.Level{}, byID: map[string]oapi.Level{}, rules: map[string]sim.Level{}, reg: reg}
	for _, f := range files { // LoadDir sorts by name: the id order
		l := publicLevel(f)
		r.levels = append(r.levels, l)
		r.byID[l.Id] = l
		r.rules[l.Id] = f.Level
	}
	return r
}

func (h *rest) ListLevels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.levels)
}

func (h *rest) GetLevel(w http.ResponseWriter, _ *http.Request, id oapi.LevelID) {
	l, ok := h.byID[id]
	if !ok {
		writeProblem(w, http.StatusNotFound, "no such level", "")
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// ValidatePipeline answers 200 whether or not the pipeline is valid (spec 0006 item 9).
func (h *rest) ValidatePipeline(w http.ResponseWriter, r *http.Request, id oapi.LevelID) {
	var req oapi.Pipeline
	if !readBody(w, r, &req) {
		return
	}
	if detail, field, ok := checkPipelineShape(req, ""); !ok {
		writeProblem(w, http.StatusBadRequest, detail, field)
		return
	}
	lvl, ok := h.rules[id]
	if !ok {
		writeProblem(w, http.StatusNotFound, "no such level", "")
		return
	}
	errs := pipelineErrors(pipeline.Validate(lvl, simPipeline(req)))
	writeJSON(w, http.StatusOK, oapi.Validation{Valid: len(errs) == 0, Errors: errs})
}

// pipelineErrors maps the validator's problems to the wire, with no null lists.
func pipelineErrors(problems []pipeline.Problem) []oapi.PipelineError {
	out := make([]oapi.PipelineError, 0, len(problems))
	for _, p := range problems {
		e := oapi.PipelineError{
			Code: oapi.PipelineErrorCode(p.Code), Message: p.Message,
			Blocks: []oapi.BlockKind{}, Edges: [][]string{},
		}
		for _, b := range p.Blocks {
			e.Blocks = append(e.Blocks, oapi.BlockKind(b))
		}
		for _, c := range p.Edges {
			e.Edges = append(e.Edges, []string{c.From, c.To})
		}
		out = append(out, e)
	}
	return out
}

// readBody applies the request rules of spec 0005 item 9 and decodes the body. On failure it
// has already answered.
func readBody(w http.ResponseWriter, r *http.Request, into any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "the body must be application/json", "")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeProblem(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the body is over %d bytes", maxBodyBytes), "")
			return false
		}
		writeProblem(w, http.StatusBadRequest, "the body could not be read", "")
		return false
	}
	if detail, field, ok := decodeStrict(body, into); !ok {
		writeProblem(w, http.StatusBadRequest, detail, field)
		return false
	}
	return true
}

func (h *rest) StartRun(w http.ResponseWriter, r *http.Request) {
	var req oapi.StartRun
	if !readBody(w, r, &req) {
		return
	}
	if detail, field, ok := validateStartRun(req); !ok {
		writeProblem(w, http.StatusBadRequest, detail, field)
		return
	}
	lvl, ok := h.rules[req.Level]
	if !ok {
		writeProblem(w, http.StatusNotFound, "no such level", "level")
		return
	}
	p := simPipeline(req.Pipeline)
	if errs := pipelineErrors(pipeline.Validate(lvl, p)); len(errs) > 0 {
		writeInvalidPipeline(w, errs)
		return
	}
	info, err := h.reg.Start(sessionFrom(r.Context()), clientIP(r), req.Level, p)
	var pe game.PipelineError
	switch {
	case err == nil:
	case errors.Is(err, game.ErrUnknownLevel):
		writeProblem(w, http.StatusNotFound, "no such level", "level")
		return
	case errors.As(err, &pe):
		writeProblem(w, http.StatusUnprocessableEntity, "the engine can't run this pipeline: "+pe.Err.Error(), "pipeline")
		return
	case errors.Is(err, game.ErrTooManyForIP):
		writeProblem(w, http.StatusTooManyRequests, "too many runs from this address; finish one first", "")
		return
	case errors.Is(err, game.ErrBusy), errors.Is(err, game.ErrClosing):
		w.Header().Set("Retry-After", "30")
		writeProblem(w, http.StatusServiceUnavailable, "the server can't start a run now; try again shortly", "")
		return
	default:
		writeProblem(w, http.StatusInternalServerError, "", "")
		return
	}
	writeJSON(w, http.StatusCreated, oapi.Run{Id: info.ID, Level: info.Level, AttachBy: info.AttachBy.UTC()})
}

// decodeStrict decodes one JSON value, refusing unknown fields and trailing data. On
// failure it returns a detail and the field at fault, if known.
func decodeStrict(body []byte, into any) (detail, field string, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	err := dec.Decode(into)
	if err == nil {
		if _, extra := dec.Token(); extra != io.EOF {
			return "the body holds more than one JSON value", "", false
		}
		return "", "", true
	}
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &typeErr):
		return "wrong type, want " + typeErr.Type.String(), typeErr.Field, false
	case strings.HasPrefix(err.Error(), `json: unknown field "`):
		name := strings.TrimSuffix(strings.TrimPrefix(err.Error(), `json: unknown field "`), `"`)
		return "unknown field", name, false
	}
	return "the body is not valid JSON", "", false
}

// validateStartRun checks what api/openapi.yaml's StartRun schema says and decoding can't:
// required fields, the id pattern, block kinds and array lengths.
func validateStartRun(req oapi.StartRun) (detail, field string, ok bool) {
	p := req.Pipeline
	switch {
	case req.Level == "":
		return "missing", "level", false
	case !levelIDRule.MatchString(req.Level):
		return "must match " + levelIDRule.String(), "level", false
	case p.Blocks == nil && p.Edges == nil:
		return "missing", "pipeline", false
	}
	return checkPipelineShape(p, "pipeline.")
}

// checkPipelineShape checks the Pipeline schema; prefix is where the pipeline sits in the
// body ("" or "pipeline.").
func checkPipelineShape(p oapi.Pipeline, prefix string) (detail, field string, ok bool) {
	switch {
	case p.Blocks == nil:
		return "missing", prefix + "blocks", false
	case p.Edges == nil:
		return "missing", prefix + "edges", false
	case len(p.Blocks) > maxBlocks:
		return fmt.Sprintf("at most %d blocks", maxBlocks), prefix + "blocks", false
	case len(p.Edges) > maxEdges:
		return fmt.Sprintf("at most %d edges", maxEdges), prefix + "edges", false
	}
	for i, b := range p.Blocks {
		if !b.Valid() {
			return "unknown block kind", fmt.Sprintf("%sblocks[%d]", prefix, i), false
		}
	}
	for i, e := range p.Edges {
		if len(e) != 2 {
			return "an edge is a pair [from, to]", fmt.Sprintf("%sedges[%d]", prefix, i), false
		}
		for j, node := range e {
			if len(node) > maxEdgeNodeName {
				return fmt.Sprintf("at most %d characters", maxEdgeNodeName), fmt.Sprintf("%sedges[%d][%d]", prefix, i, j), false
			}
		}
	}
	return "", "", true
}

func simPipeline(p oapi.Pipeline) sim.Pipeline {
	out := sim.Pipeline{}
	for _, b := range p.Blocks {
		out.Blocks = append(out.Blocks, sim.BlockKind(b))
	}
	for _, e := range p.Edges {
		out.Edges = append(out.Edges, sim.Edge{From: e[0], To: e[1]})
	}
	return out
}

// clientIP is the key the per-IP cap counts runs under (spec 0005 item 14, D45): the
// client's address from Cloudflare's CF-Connecting-IP, else the connection's. The header is
// trustworthy because the server is reachable only through the Cloudflare tunnel (T6).
//
// An IPv4 address (IPv4-mapped IPv6 included) is its own key; an IPv6 address is keyed on
// its /64, the block one host usually holds, so a host can't escape the cap by rotating
// addresses inside it. Anything unparsable shares the one key "invalid": junk never buys
// extra slots. The key is never logged.
func clientIP(r *http.Request) string {
	raw := r.Header.Get("CF-Connecting-IP")
	if raw == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return invalidIP
		}
		raw = host
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return invalidIP
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

const invalidIP = "invalid"
