package provider

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// compatEnvVar turns the Terraform compatibility tests on. They run the real
// Terraform CLI, so they are kept out of the plain unit test run.
const compatEnvVar = "TF_COMPAT"

// fakeKosli is an in-memory stand-in for the Kosli API. It implements the
// endpoints the compatibility tests reach and keeps what is written to it, so
// a create, read, update and delete through the Terraform CLI behaves as it
// does against Kosli. It needs no token and creates nothing in Kosli.
type fakeKosli struct {
	t *testing.T

	mu           sync.Mutex
	clock        float64
	environments map[string]*fakeEnvironment
	controls     map[string]*fakeControl // keyed by lower-case identifier
	actions      map[int]*fakeAction
	nextAction   int

	cloudCapture  *fakeCloudCaptureSettings // nil until first enabled
	cloudAccounts map[string]*fakeCloudAccount
}

type fakeEnvironment struct {
	Org            string            `json:"org"`
	Name           string            `json:"name"`
	Type           string            `json:"type"`
	Description    string            `json:"description"`
	LastModifiedAt float64           `json:"last_modified_at"`
	LastReportedAt *float64          `json:"last_reported_at"`
	State          any               `json:"state"`
	Tags           map[string]string `json:"tags"`
	Policies       []any             `json:"policies"`
}

type fakeControl struct {
	Identifier          string            `json:"identifier"`
	Name                string            `json:"name"`
	Description         string            `json:"description"`
	Links               map[string]string `json:"links"`
	Version             int64             `json:"version"`
	CreatedAt           float64           `json:"created_at"`
	CreatedBy           string            `json:"created_by"`
	Tags                map[string]string `json:"tags"`
	Archived            bool              `json:"archived"`
	PoliciesReferencing []string          `json:"policies_referencing"`
}

type fakeActionTarget struct {
	Type           string   `json:"type"`
	Webhook        string   `json:"webhook,omitempty"`
	PayloadVersion string   `json:"payload_version,omitempty"`
	Emails         []string `json:"emails,omitempty"`
}

type fakeAction struct {
	Name           string             `json:"name"`
	Type           string             `json:"type"`
	Number         int                `json:"number"`
	Environments   []string           `json:"environments"`
	Triggers       []string           `json:"triggers"`
	Targets        []fakeActionTarget `json:"targets"`
	CreatedBy      string             `json:"created_by"`
	CreatedAt      float64            `json:"created_at"`
	LastModifiedAt float64            `json:"last_modified_at"`
}

const (
	fakeOrg  = "compat-org"
	fakeUser = "compat-user"
)

// startFakeKosli skips the test unless the compatibility tests are turned on,
// then starts a fake Kosli API and points the provider at it through the
// environment. A provider that Terraform starts as a separate process, such
// as an earlier release, inherits the same environment.
func startFakeKosli(t *testing.T) *fakeKosli {
	t.Helper()
	if os.Getenv(compatEnvVar) == "" {
		t.Skipf("Terraform compatibility tests are skipped unless %s is set", compatEnvVar)
	}

	fake := &fakeKosli{
		t:            t,
		clock:        1700000000,
		environments: map[string]*fakeEnvironment{},
		controls:     map[string]*fakeControl{},
		actions:      map[int]*fakeAction{},
		nextAction:   1,

		cloudAccounts: map[string]*fakeCloudAccount{},
	}

	server := httptest.NewServer(fake.routes())
	t.Cleanup(server.Close)

	t.Setenv("KOSLI_API_URL", server.URL)
	t.Setenv("KOSLI_API_TOKEN", "compat-token")
	t.Setenv("KOSLI_ORG", fakeOrg)

	return fake
}

func (f *fakeKosli) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("PUT /api/v2/environments/{org}", f.putEnvironment)
	mux.HandleFunc("GET /api/v2/environments/{org}/{name}", f.getEnvironment)
	mux.HandleFunc("PATCH /api/v2/environments/{org}/{name}", f.patchEnvironment)
	mux.HandleFunc("PUT /api/v2/environments/{org}/{name}/rename", f.renameEnvironment)
	mux.HandleFunc("PUT /api/v2/environments/{org}/{name}/archive", f.archiveEnvironment)

	mux.HandleFunc("PATCH /api/v2/tags/{org}/{type}/{id}", f.patchTags)

	mux.HandleFunc("POST /api/v2/controls/{org}", f.postControl)
	mux.HandleFunc("GET /api/v2/controls/{org}", f.listControls)
	mux.HandleFunc("GET /api/v2/controls/{org}/{identifier}", f.getControl)
	mux.HandleFunc("PUT /api/v2/controls/{org}/{identifier}", f.putControl)
	mux.HandleFunc("POST /api/v2/controls/{org}/{identifier}/archive", f.archiveControl)

	mux.HandleFunc("PUT /api/v2/actions/{org}/environments", f.putAction)
	mux.HandleFunc("PUT /api/v2/actions/{org}/environments/{number}", f.putActionByNumber)
	mux.HandleFunc("GET /api/v2/actions/{org}", f.listActions)
	mux.HandleFunc("GET /api/v2/actions/{org}/{number}", f.getAction)
	mux.HandleFunc("DELETE /api/v2/actions/{org}/{number}", f.deleteAction)

	mux.HandleFunc("GET /api/v2/cloud-capture/{org}", f.getCloudCaptureConfig)
	mux.HandleFunc("PUT /api/v2/cloud-capture/{org}/settings", f.putCloudCaptureSettings)
	mux.HandleFunc("GET /api/v2/cloud-capture/{org}/accounts/{provider}/{id}", f.getCloudAccount)
	mux.HandleFunc("PUT /api/v2/cloud-capture/{org}/accounts/{provider}/{id}", f.putCloudAccount)
	mux.HandleFunc("DELETE /api/v2/cloud-capture/{org}/accounts/{provider}/{id}", f.deleteCloudAccount)

	// A request the fake does not implement fails the test. 501 is the one
	// server error the client does not retry.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.t.Errorf("the fake Kosli API has no handler for %s %s", r.Method, r.URL.Path)
		fakeError(w, http.StatusNotImplemented, "not implemented by the fake Kosli API")
	})

	return mux
}

// now returns a timestamp later than every one handed out before.
func (f *fakeKosli) now() float64 {
	f.clock++
	return f.clock
}

func fakeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func fakeError(w http.ResponseWriter, status int, message string) {
	fakeJSON(w, status, map[string]string{"message": message})
}

func fakeDecode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		fakeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// Environments

func (f *fakeKosli) putEnvironment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Type        string `json:"type"`
		Description string `json:"description"`
	}
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	env, exists := f.environments[body.Name]
	if !exists {
		env = &fakeEnvironment{
			Org:      r.PathValue("org"),
			Name:     body.Name,
			Tags:     map[string]string{},
			Policies: []any{},
		}
		f.environments[body.Name] = env
	}
	env.Type = body.Type
	env.Description = strings.TrimSpace(body.Description)
	env.LastModifiedAt = f.now()

	fakeJSON(w, http.StatusCreated, env)
}

func (f *fakeKosli) getEnvironment(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	env, ok := f.environments[r.PathValue("name")]
	if !ok {
		fakeError(w, http.StatusNotFound, "environment not found")
		return
	}
	fakeJSON(w, http.StatusOK, env)
}

func (f *fakeKosli) patchEnvironment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Description *string `json:"description"`
	}
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	env, ok := f.environments[r.PathValue("name")]
	if !ok {
		fakeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if body.Description != nil {
		env.Description = strings.TrimSpace(*body.Description)
	}
	env.LastModifiedAt = f.now()

	fakeJSON(w, http.StatusOK, env)
}

func (f *fakeKosli) renameEnvironment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		NewName string `json:"new_name"`
	}
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	name := r.PathValue("name")
	env, ok := f.environments[name]
	if !ok {
		fakeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if _, taken := f.environments[body.NewName]; taken {
		fakeError(w, http.StatusConflict, "an environment with that name already exists")
		return
	}
	delete(f.environments, name)
	env.Name = body.NewName
	env.LastModifiedAt = f.now()
	f.environments[body.NewName] = env

	fakeJSON(w, http.StatusOK, env)
}

func (f *fakeKosli) archiveEnvironment(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	name := r.PathValue("name")
	if _, ok := f.environments[name]; !ok {
		fakeError(w, http.StatusNotFound, "environment not found")
		return
	}
	delete(f.environments, name)

	fakeJSON(w, http.StatusOK, map[string]string{})
}

func (f *fakeKosli) hasEnvironment(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.environments[name]
	return ok
}

// Tags

func (f *fakeKosli) patchTags(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SetTags    map[string]string `json:"set_tags"`
		RemoveTags []string          `json:"remove_tags"`
	}
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	var tags map[string]string
	id := r.PathValue("id")
	switch resourceType := r.PathValue("type"); resourceType {
	case "environment":
		if env, ok := f.environments[id]; ok {
			tags = env.Tags
		}
	case "control":
		if control, ok := f.controls[strings.ToLower(id)]; ok {
			tags = control.Tags
		}
	default:
		f.t.Errorf("the fake Kosli API does not tag resources of type %q", resourceType)
		fakeError(w, http.StatusNotImplemented, "resource type not implemented by the fake Kosli API")
		return
	}
	if tags == nil {
		fakeError(w, http.StatusNotFound, "resource not found")
		return
	}

	maps.Copy(tags, body.SetTags)
	for _, key := range body.RemoveTags {
		delete(tags, key)
	}

	fakeJSON(w, http.StatusOK, map[string]string{})
}

// Controls

func (f *fakeKosli) postControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Identifier  string            `json:"identifier"`
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Links       map[string]string `json:"links"`
	}
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	key := strings.ToLower(body.Identifier)
	if _, exists := f.controls[key]; exists {
		fakeError(w, http.StatusConflict, "a control with that identifier already exists")
		return
	}
	control := &fakeControl{
		Identifier: body.Identifier,
		// Kosli strips the whitespace around top-level strings, which is
		// what makes the provider keep the configured spelling.
		Name:                strings.TrimSpace(body.Name),
		Description:         strings.TrimSpace(body.Description),
		Links:               fakeLinks(body.Links),
		Version:             1,
		CreatedAt:           f.now(),
		CreatedBy:           fakeUser,
		Tags:                map[string]string{},
		PoliciesReferencing: []string{},
	}
	f.controls[key] = control

	fakeJSON(w, http.StatusCreated, control)
}

// fakeLinks stores link URLs without a trailing slash. Kosli rewrites link
// URLs in several ways the provider cannot reproduce; this is one of them.
func fakeLinks(links map[string]string) map[string]string {
	stored := make(map[string]string, len(links))
	for name, url := range links {
		stored[name] = strings.TrimSuffix(url, "/")
	}
	return stored
}

func (f *fakeKosli) listControls(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	search := strings.ToLower(query.Get("search"))
	includeArchived := query.Get("archived") == "true"

	f.mu.Lock()
	defer f.mu.Unlock()

	matches := []*fakeControl{}
	for _, control := range f.controls {
		if control.Archived && !includeArchived {
			continue
		}
		if search != "" &&
			!strings.Contains(strings.ToLower(control.Identifier), search) &&
			!strings.Contains(strings.ToLower(control.Name), search) {
			continue
		}
		matches = append(matches, control)
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Identifier < matches[j].Identifier })

	fakeJSON(w, http.StatusOK, map[string]any{
		"page":        1,
		"per_page":    len(matches),
		"total_pages": 1,
		"total_count": len(matches),
		"controls":    matches,
	})
}

func (f *fakeKosli) getControl(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	control, ok := f.controls[strings.ToLower(r.PathValue("identifier"))]
	if !ok {
		fakeError(w, http.StatusNotFound, "control not found")
		return
	}
	fakeJSON(w, http.StatusOK, control)
}

func (f *fakeKosli) putControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Links       map[string]string `json:"links"`
	}
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	control, ok := f.controls[strings.ToLower(r.PathValue("identifier"))]
	if !ok {
		fakeError(w, http.StatusNotFound, "control not found")
		return
	}
	control.Name = strings.TrimSpace(body.Name)
	control.Description = strings.TrimSpace(body.Description)
	control.Links = fakeLinks(body.Links)
	control.Version++
	control.CreatedAt = f.now()

	fakeJSON(w, http.StatusOK, control)
}

func (f *fakeKosli) archiveControl(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	control, ok := f.controls[strings.ToLower(r.PathValue("identifier"))]
	if !ok {
		fakeError(w, http.StatusNotFound, "control not found")
		return
	}
	control.Archived = true

	fakeJSON(w, http.StatusOK, control)
}

// Actions

type fakeActionBody struct {
	Name         string             `json:"name"`
	Type         string             `json:"type"`
	Environments []string           `json:"environments"`
	Triggers     []string           `json:"triggers"`
	Targets      []fakeActionTarget `json:"targets"`
}

func (f *fakeKosli) storeAction(action *fakeAction, body fakeActionBody) {
	action.Name = body.Name
	action.Type = body.Type
	action.Environments = body.Environments
	action.Triggers = body.Triggers
	action.Targets = body.Targets
	action.LastModifiedAt = f.now()
}

func (f *fakeKosli) putAction(w http.ResponseWriter, r *http.Request) {
	var body fakeActionBody
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	var action *fakeAction
	for _, existing := range f.actions {
		if existing.Name == body.Name {
			action = existing
		}
	}
	if action == nil {
		action = &fakeAction{Number: f.nextAction, CreatedBy: fakeUser, CreatedAt: f.now()}
		f.actions[action.Number] = action
		f.nextAction++
	}
	f.storeAction(action, body)

	fakeJSON(w, http.StatusCreated, action)
}

func (f *fakeKosli) actionByNumber(w http.ResponseWriter, r *http.Request) *fakeAction {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		fakeError(w, http.StatusNotFound, "action not found")
		return nil
	}
	action, ok := f.actions[number]
	if !ok {
		fakeError(w, http.StatusNotFound, "action not found")
		return nil
	}
	return action
}

func (f *fakeKosli) putActionByNumber(w http.ResponseWriter, r *http.Request) {
	var body fakeActionBody
	if !fakeDecode(w, r, &body) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	action := f.actionByNumber(w, r)
	if action == nil {
		return
	}
	f.storeAction(action, body)

	fakeJSON(w, http.StatusOK, action)
}

func (f *fakeKosli) listActions(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	actions := make([]*fakeAction, 0, len(f.actions))
	for _, action := range f.actions {
		actions = append(actions, action)
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].Number < actions[j].Number })

	fakeJSON(w, http.StatusOK, actions)
}

func (f *fakeKosli) getAction(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	action := f.actionByNumber(w, r)
	if action == nil {
		return
	}
	fakeJSON(w, http.StatusOK, action)
}

func (f *fakeKosli) deleteAction(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	action := f.actionByNumber(w, r)
	if action == nil {
		return
	}
	delete(f.actions, action.Number)

	fakeJSON(w, http.StatusOK, map[string]string{})
}
