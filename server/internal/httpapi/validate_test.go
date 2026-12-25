package httpapi

// Spec 0006 items 9 and 10: the validate endpoint, and the same rules when a run starts.
// Responses are decoded from raw JSON with local structs, to hold the wire shape itself.

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/game"
)

const (
	linearValid = `{"blocks":["lint","unit","build","prod"],"edges":[["start","lint"],["lint","unit"],["unit","build"],["build","prod"]]}`
	// sim.New can run this one, but it has no Build.
	linearNoBuild    = `{"blocks":["lint","prod"],"edges":[["start","lint"],["lint","prod"]]}`
	linearNoBuildRun = `{"level":"sample-linear","pipeline":` + linearNoBuild + `}`
	validateLinear   = "/api/levels/sample-linear/validate"
)

func (a *api) validate(path, body, cookie string) reply {
	a.t.Helper()
	return a.do("POST", path, body, cookie, map[string]string{"Content-Type": "application/json"})
}

type wireError struct {
	Code    string     `json:"code"`
	Message string     `json:"message"`
	Blocks  []string   `json:"blocks"`
	Edges   [][]string `json:"edges"`
}

// decodeErrors checks each error's shape: exactly code, message, blocks and edges, with the
// lists never null.
func decodeErrors(t *testing.T, raw json.RawMessage) []wireError {
	t.Helper()
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		t.Fatalf("errors = %s, want an array (err %v)", raw, err)
	}
	for _, item := range items {
		keys := []string{}
		for k, v := range item {
			keys = append(keys, k)
			if string(v) == "null" {
				t.Errorf("errors = %s: %s is null", raw, k)
			}
		}
		slices.Sort(keys)
		if want := []string{"blocks", "code", "edges", "message"}; !slices.Equal(keys, want) {
			t.Errorf("error fields = %v, want %v", keys, want)
		}
	}
	var out []wireError
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("errors = %s: %v", raw, err)
	}
	for _, e := range out {
		if e.Message == "" {
			t.Errorf("error %s: empty message", e.Code)
		}
	}
	return out
}

// verdict checks a 200 {valid, errors} and returns it.
func verdict(t *testing.T, r reply) (bool, []wireError) {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", r.status, r.body)
	}
	if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	if len(body) != 2 || body["valid"] == nil || body["errors"] == nil {
		t.Fatalf("body = %s, want exactly valid and errors", r.body)
	}
	var valid bool
	if err := json.Unmarshal(body["valid"], &valid); err != nil {
		t.Fatalf("valid = %s: %v", body["valid"], err)
	}
	errs := decodeErrors(t, body["errors"])
	if valid != (len(errs) == 0) {
		t.Errorf("valid = %v with %d errors; valid is true exactly when errors is empty", valid, len(errs))
	}
	return valid, errs
}

func TestValidateAValidPipeline(t *testing.T) { // item 9
	a := newAPI(t, game.Config{})
	r := a.validate(validateLinear, linearValid, "")
	valid, _ := verdict(t, r)
	if !valid {
		t.Errorf("body = %s, want valid", r.body)
	}
	if !strings.Contains(strings.ReplaceAll(string(r.body), " ", ""), `"errors":[]`) {
		t.Errorf("body = %s, want errors [] rather than null", r.body)
	}
}

func TestValidateAnInvalidPipelineIsStill200(t *testing.T) { // items 1, 9
	a := newAPI(t, game.Config{})
	cases := []struct {
		name, path, body string
		code             string
		blocks           []string
		edges            [][]string
	}{
		{"the starting canvas", validateLinear, `{"blocks":["prod"],"edges":[]}`,
			"missing_block", []string{}, [][]string{}},
		{"not connected", validateLinear,
			`{"blocks":["unit","build","prod"],"edges":[["start","build"],["build","prod"]]}`,
			"not_connected", []string{"unit"}, [][]string{}},
		{"a bad connection with an unrecognised name", validateLinear,
			`{"blocks":["build","prod"],"edges":[["start","build"],["build","prod"],["zz-warp","build"]]}`,
			"bad_connection", []string{}, [][]string{{"zz-warp", "build"}}},
		{"a block the level doesn't offer", validateLinear,
			`{"blocks":["security","build","prod"],"edges":[["start","security"],["security","build"],["build","prod"]]}`,
			"not_available", []string{"security"}, [][]string{}},
		{"Canary not last", "/api/levels/sample-parallel/validate",
			`{"blocks":["security","build","canary","prod"],"edges":[["start","security"],["security","build"],["build","canary"],["canary","prod"],["build","prod"]]}`,
			"canary_not_last", []string{"canary"}, [][]string{{"build", "prod"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := a.validate(c.path, c.body, "")
			valid, errs := verdict(t, r)
			if valid || len(errs) != 1 {
				t.Fatalf("body = %s, want one error %s", r.body, c.code)
			}
			got := errs[0]
			if got.Code != c.code || !reflect.DeepEqual(got.Blocks, c.blocks) || !reflect.DeepEqual(got.Edges, c.edges) {
				t.Errorf("error = %+v, want code %s, blocks %v, edges %v", got, c.code, c.blocks, c.edges)
			}
			if strings.Contains(got.Message, "zz-warp") {
				t.Errorf("message %q quotes a name from the request", got.Message)
			}
		})
	}
}

func TestValidateGivesTheSameBytesForTheSameRequest(t *testing.T) { // item 6
	a := newAPI(t, game.Config{})
	const body = `{"blocks":["unit","lint","prod"],"edges":[["lint","unit"],["unit","lint"],["prod","lint"]]}`
	first := a.validate(validateLinear, body, "")
	verdict(t, first)
	for range 20 {
		if r := a.validate(validateLinear, body, ""); string(r.body) != string(first.body) {
			t.Fatalf("body %s differs from the first %s", r.body, first.body)
		}
	}
}

func TestValidateAnUnknownLevelIs404(t *testing.T) { // item 9
	a := newAPI(t, game.Config{})
	verdict(t, a.validate(validateLinear, linearValid, "")) // the endpoint exists
	wantProblem(t, a.validate("/api/levels/nope/validate", linearValid, ""), http.StatusNotFound)
}

func TestValidateRefusesBadRequests(t *testing.T) { // item 9: spec 0005 item 9's request rules
	a := newAPI(t, game.Config{})
	body := func(blocks, edges string) string { return `{"blocks":` + blocks + `,"edges":` + edges + `}` }
	manyEdges := "[" + strings.TrimSuffix(strings.Repeat(`["start","prod"],`, 65), ",") + "]"
	cases := []struct {
		name, body, contentType string
		status                  int
		field                   string
	}{
		{"not JSON content", linearValid, "text/plain", 415, ""},
		{"no content type", linearValid, "", 415, ""},
		{"over 16 KiB", linearValid + strings.Repeat(" ", 16<<10), "application/json", 413, ""},
		{"invalid JSON", `{"blocks":`, "application/json", 400, ""},
		{"no blocks", `{"edges":[]}`, "application/json", 400, "blocks"},
		{"no edges", `{"blocks":["prod"]}`, "application/json", 400, "edges"},
		{"blocks of the wrong type", body(`"prod"`, `[]`), "application/json", 400, "blocks"},
		{"unknown field", `{"blocks":[],"edges":[],"colour":1}`, "application/json", 400, "colour"},
		{"unknown block kind", body(`["teleport"]`, `[]`), "application/json", 400, "blocks"},
		{"eight blocks", body(`["lint","lint","lint","lint","lint","lint","lint","lint"]`, `[]`), "application/json", 400, "blocks"},
		{"65 connections", body(`["prod"]`, manyEdges), "application/json", 400, "edges"},
		{"connection of three", body(`["prod"]`, `[["start","prod","prod"]]`), "application/json", 400, "edges"},
		{"connection of one", body(`["prod"]`, `[["start"]]`), "application/json", 400, "edges"},
		{"a name of 17 characters", body(`["prod"]`, `[["start","abcdefghijklmnopq"]]`), "application/json", 400, "edges"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := map[string]string{}
			if c.contentType != "" {
				h["Content-Type"] = c.contentType
			}
			p := wantProblem(t, a.do("POST", validateLinear, c.body, "", h), c.status)
			if c.field != "" && !strings.Contains(p.Field, c.field) {
				t.Errorf("field = %q, want it to name %q", p.Field, c.field)
			}
		})
	}
}

func TestValidateAcceptsABodyOfExactly16KiB(t *testing.T) { // item 9
	a := newAPI(t, game.Config{})
	padded := linearValid + strings.Repeat(" ", 16<<10-len(linearValid))
	r := a.do("POST", validateLinear, padded, "", map[string]string{"Content-Type": "application/json; charset=utf-8"})
	if valid, _ := verdict(t, r); !valid {
		t.Errorf("body = %s, want valid", r.body)
	}
}

func TestValidateCreatesNoRunAndCountsTowardsNoLimit(t *testing.T) { // item 9
	a := newAPI(t, game.Config{MaxRuns: 1, MaxRunsPerIP: 1})
	for range 5 {
		verdict(t, a.validate(validateLinear, linearValid, a.guest()))
	}
	a.startRun(linearRun, a.guest()) // the one slot is still free
	verdict(t, a.validate(validateLinear, linearValid, a.guest()))
}

func TestValidateLeavesTheSessionsRunAlone(t *testing.T) { // item 9
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie, _, s := a.liveRun(ctx)
	verdict(t, a.validate(validateLinear, linearValid, cookie))
	s.read(3) // still streaming
}

// refusedRun checks a 422 and returns its errors.
func refusedRun(t *testing.T, r reply) []wireError {
	t.Helper()
	wantProblem(t, r, http.StatusUnprocessableEntity)
	if r.status != http.StatusUnprocessableEntity {
		t.FailNow()
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	if body["errors"] == nil {
		t.Fatalf("body = %s, want the problem to carry errors", r.body)
	}
	return decodeErrors(t, body["errors"])
}

func TestStartRunAppliesTheValidator(t *testing.T) { // item 10
	a := newAPI(t, game.Config{MaxRuns: 1})
	errs := refusedRun(t, a.post(linearNoBuildRun, a.guest(), nil))
	if len(errs) != 1 || errs[0].Code != "missing_block" || !strings.Contains(errs[0].Message, "Build") {
		t.Errorf("errors = %+v, want one missing_block naming Build", errs)
	}
	a.startRun(linearRun, a.guest()) // no run was created: the one slot is free
}

func TestStartRunGivesTheSameErrorsAsValidate(t *testing.T) { // item 10, D19
	a := newAPI(t, game.Config{})
	cases := map[string]string{
		"sim.New refuses it too":   `{"blocks":["lint","unit","prod"],"edges":[["start","lint"],["lint","unit"],["unit","lint"],["prod","unit"]]}`,
		"sim.New alone accepts it": linearNoBuild,
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			_, want := verdict(t, a.validate(validateLinear, p, ""))
			got := refusedRun(t, a.post(`{"level":"sample-linear","pipeline":`+p+`}`, "", nil))
			if len(want) == 0 || !reflect.DeepEqual(got, want) {
				t.Errorf("422 errors = %+v, validate errors = %+v; want the same, not empty", got, want)
			}
		})
	}
}

func TestARefusedStartLeavesThePreviousRunAlive(t *testing.T) { // item 10
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie, r, s := a.liveRun(ctx)
	refusedRun(t, a.post(linearNoBuildRun, cookie, nil))
	s.read(3) // still streaming on the same connection
	if _, ok := a.reg.Record(r.ID); !ok {
		t.Error("the previous run is gone")
	}
}
