package webproto

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type statusRecorder struct {
	writer http.ResponseWriter
	status int
}

func newStatusRecorder(w http.ResponseWriter) *statusRecorder {
	return &statusRecorder{writer: w, status: http.StatusOK}
}

func (r *statusRecorder) Header() http.Header { return r.writer.Header() }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.writer.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	return r.writer.Write(p)
}

func (r *statusRecorder) statusCode() int { return r.status }

type httpAPI struct {
	engine *engine
	webFS  fs.FS
}

func newHTTPAPI(eng *engine, webFS fs.FS) *httpAPI {
	return &httpAPI{engine: eng, webFS: webFS}
}

func (e *engine) httpHandler(assets fs.FS, fallback http.Handler) http.Handler {
	sub, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	return newHTTPAPI(e, sub).handler(fallback)
}

func (a *httpAPI) handler(fallback http.Handler) http.Handler {
	if fallback == nil {
		fallback = http.NotFoundHandler()
	}

	apiRoutes := http.NewServeMux()
	apiRoutes.HandleFunc("GET /prototype/api/today", a.handleGetToday)
	apiRoutes.HandleFunc("POST /prototype/api/today/tasks", a.handleAddTask)
	apiRoutes.HandleFunc("POST /prototype/api/today/retire", a.handleRetireToday)
	apiRoutes.HandleFunc("GET /prototype/api/today/past", a.handlePastBuckets)
	apiRoutes.HandleFunc("POST /prototype/api/today/rollover", a.handleRollover)
	apiRoutes.HandleFunc("PATCH /prototype/api/tasks/{id}", a.handleUpdateTask)
	apiRoutes.HandleFunc("POST /prototype/api/tasks/{id}/archive", a.handleArchiveTask)
	apiRoutes.HandleFunc("GET /prototype/api/tasks/{id}/steps", a.handleListSteps)
	apiRoutes.HandleFunc("POST /prototype/api/tasks/{id}/steps", a.handleAddStep)
	apiRoutes.HandleFunc("POST /prototype/api/steps/{id}/toggle-ai", a.handleToggleStepAI)
	apiRoutes.HandleFunc("PATCH /prototype/api/steps/{id}", a.handleUpdateStep)
	apiRoutes.HandleFunc("POST /prototype/api/steps/{id}/archive", a.handleArchiveStep)
	apiRoutes.HandleFunc("GET /prototype/api/lists", a.handleListHub)
	apiRoutes.HandleFunc("POST /prototype/api/lists", a.handleCreateList)
	apiRoutes.HandleFunc("GET /prototype/api/lists/{id}", a.handleGetList)
	apiRoutes.HandleFunc("POST /prototype/api/lists/{id}/items", a.handleAddListItem)
	apiRoutes.HandleFunc("PATCH /prototype/api/lists/{id}/items/{itemId}", a.handleUpdateListItem)
	apiRoutes.HandleFunc("PATCH /prototype/api/lists/{id}/states", a.handleUpdateListStates)
	apiRoutes.HandleFunc("GET /prototype/api/search", a.handleSearch)
	apiRoutes.HandleFunc("GET /prototype/api/pipelines", a.handleListPipelines)
	apiRoutes.HandleFunc("PATCH /prototype/api/pipelines/{id}", a.handleUpdatePipeline)
	apiRoutes.HandleFunc("POST /prototype/api/pipelines/{id}/stages", a.handleAddStage)
	apiRoutes.HandleFunc("POST /prototype/api/pipelines/{id}/run", a.handleStartRun)
	apiRoutes.HandleFunc("GET /prototype/api/pipelines/runs", a.handleListRuns)
	apiRoutes.HandleFunc("GET /prototype/api/pipelines/runs/{id}", a.handleGetRun)
	apiRoutes.HandleFunc("POST /prototype/api/actions/invoke", a.handleInvokeAction)
	apiRoutes.HandleFunc("GET /prototype/api/spec", a.handleGetSpec)
	apiRoutes.HandleFunc("PUT /prototype/api/spec/elements/{id}", a.handleUpdateElement)
	apiRoutes.HandleFunc("POST /prototype/api/spec/elements", a.handleAddElement)
	apiRoutes.HandleFunc("DELETE /prototype/api/spec/elements/{id}", a.handleRemoveElement)
	apiRoutes.HandleFunc("POST /prototype/api/spec/reset", a.handleResetSpec)
	apiRoutes.HandleFunc("GET /prototype/api/spec/map.md", a.handleExportMap)
	apiRoutes.HandleFunc("GET /prototype/api/trace", a.handleGetTrace)

	protectedAPI := http.NewCrossOriginProtection().Handler(apiRoutes)
	fileServer := http.StripPrefix("/prototype/", http.FileServer(http.FS(a.webFS)))

	mux := http.NewServeMux()
	mux.HandleFunc("/prototype/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		rec := newStatusRecorder(w)
		start := time.Now()
		protectedAPI.ServeHTTP(rec, r)
		if r.URL.Path != "/prototype/api/trace" {
			a.engine.recordTrace(r.Method, r.URL.Path, rec.statusCode(), time.Since(start).Milliseconds(), "")
		}
	})
	mux.HandleFunc("GET /prototype", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/prototype/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/prototype/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fileServer.ServeHTTP(w, r)
	})
	mux.Handle("/", fallback)
	return mux
}

func (a *httpAPI) handleGetToday(w http.ResponseWriter, r *http.Request) {
	bucket, err := a.engine.activeToday(r.Context())
	a.writeResult(w, http.StatusOK, bucket, err)
}

func (a *httpAPI) handleAddTask(w http.ResponseWriter, r *http.Request) {
	var input TaskCreateInput
	if !decodeJSONBody(w, r, &input, true) {
		return
	}
	task, err := a.engine.addTask(r.Context(), input)
	a.writeResult(w, http.StatusCreated, task, err)
}

func (a *httpAPI) handleRetireToday(w http.ResponseWriter, r *http.Request) {
	bucket, err := a.engine.retireToday(r.Context())
	a.writeResult(w, http.StatusOK, bucket, err)
}

func (a *httpAPI) handlePastBuckets(w http.ResponseWriter, r *http.Request) {
	buckets, err := a.engine.pastBuckets(r.Context())
	a.writeResult(w, http.StatusOK, map[string]any{"buckets": buckets}, err)
}

func (a *httpAPI) handleRollover(w http.ResponseWriter, r *http.Request) {
	var input RolloverInput
	if !decodeJSONBody(w, r, &input, false) {
		return
	}
	rolled, err := a.engine.rollover(r.Context(), input)
	a.writeResult(w, http.StatusOK, map[string]any{"tasks": rolled}, err)
}

func (a *httpAPI) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	var patch TaskPatch
	if !decodeJSONBody(w, r, &patch, false) {
		return
	}
	task, err := a.engine.updateTask(r.Context(), r.PathValue("id"), patch)
	a.writeResult(w, http.StatusOK, task, err)
}

func (a *httpAPI) handleArchiveTask(w http.ResponseWriter, r *http.Request) {
	task, err := a.engine.archiveTask(r.Context(), r.PathValue("id"))
	a.writeResult(w, http.StatusOK, task, err)
}

func (a *httpAPI) handleListSteps(w http.ResponseWriter, r *http.Request) {
	steps, err := a.engine.listSteps(r.Context(), r.PathValue("id"))
	a.writeResult(w, http.StatusOK, map[string]any{"steps": steps}, err)
}

func (a *httpAPI) handleAddStep(w http.ResponseWriter, r *http.Request) {
	var input StepCreateInput
	if !decodeJSONBody(w, r, &input, false) {
		return
	}
	step, err := a.engine.addStep(r.Context(), r.PathValue("id"), input)
	a.writeResult(w, http.StatusCreated, step, err)
}

func (a *httpAPI) handleToggleStepAI(w http.ResponseWriter, r *http.Request) {
	step, err := a.engine.toggleStepAI(r.Context(), r.PathValue("id"))
	a.writeResult(w, http.StatusOK, step, err)
}

func (a *httpAPI) handleUpdateStep(w http.ResponseWriter, r *http.Request) {
	var patch StepPatch
	if !decodeJSONBody(w, r, &patch, false) {
		return
	}
	step, err := a.engine.updateStep(r.Context(), r.PathValue("id"), patch)
	a.writeResult(w, http.StatusOK, step, err)
}

func (a *httpAPI) handleArchiveStep(w http.ResponseWriter, r *http.Request) {
	step, err := a.engine.archiveStep(r.Context(), r.PathValue("id"))
	a.writeResult(w, http.StatusOK, step, err)
}

func (a *httpAPI) handleListHub(w http.ResponseWriter, r *http.Request) {
	hub, err := a.engine.listsHub(r.Context())
	a.writeResult(w, http.StatusOK, hub, err)
}

func (a *httpAPI) handleCreateList(w http.ResponseWriter, r *http.Request) {
	var input ListCreateInput
	if !decodeJSONBody(w, r, &input, false) {
		return
	}
	detail, err := a.engine.createList(r.Context(), input)
	a.writeResult(w, http.StatusCreated, detail, err)
}

func (a *httpAPI) handleGetList(w http.ResponseWriter, r *http.Request) {
	detail, err := a.engine.getList(r.Context(), r.PathValue("id"))
	a.writeResult(w, http.StatusOK, detail, err)
}

func (a *httpAPI) handleAddListItem(w http.ResponseWriter, r *http.Request) {
	var input ListItemCreateInput
	if !decodeJSONBody(w, r, &input, true) {
		return
	}
	item, err := a.engine.addListItem(r.Context(), r.PathValue("id"), input)
	a.writeResult(w, http.StatusCreated, item, err)
}

func (a *httpAPI) handleUpdateListItem(w http.ResponseWriter, r *http.Request) {
	var patch ListItemPatch
	if !decodeJSONBody(w, r, &patch, false) {
		return
	}
	item, err := a.engine.updateListItem(r.Context(), r.PathValue("id"), r.PathValue("itemId"), patch)
	a.writeResult(w, http.StatusOK, item, err)
}

func (a *httpAPI) handleUpdateListStates(w http.ResponseWriter, r *http.Request) {
	var input StatesUpdateInput
	if !decodeJSONBody(w, r, &input, false) {
		return
	}
	detail, err := a.engine.updateListStates(r.Context(), r.PathValue("id"), input)
	a.writeResult(w, http.StatusOK, detail, err)
}

func (a *httpAPI) handleSearch(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	query := SearchQuery{
		Query:    strings.TrimSpace(values.Get("q")),
		Status:   strings.TrimSpace(values.Get("status")),
		Tag:      strings.TrimSpace(values.Get("tag")),
		Assignee: strings.TrimSpace(values.Get("assignee")),
		Kind:     strings.TrimSpace(values.Get("kind")),
		GroupBy:  strings.TrimSpace(values.Get("groupBy")),
	}
	if rawAI := strings.TrimSpace(values.Get("aiCapable")); rawAI != "" {
		if parsed, err := strconv.ParseBool(rawAI); err == nil {
			query.AICapable = &parsed
		} else {
			writeJSONError(w, http.StatusBadRequest, "aiCapable must be true or false")
			return
		}
	}
	res, err := a.engine.search(r.Context(), query)
	a.writeResult(w, http.StatusOK, res, err)
}

func (a *httpAPI) handleListPipelines(w http.ResponseWriter, r *http.Request) {
	pipes, err := a.engine.listPipelines(r.Context())
	a.writeResult(w, http.StatusOK, map[string]any{"pipelines": pipes}, err)
}

func (a *httpAPI) handleUpdatePipeline(w http.ResponseWriter, r *http.Request) {
	var patch PipelinePatch
	if !decodeJSONBody(w, r, &patch, false) {
		return
	}
	pipe, err := a.engine.updatePipeline(r.Context(), r.PathValue("id"), patch)
	a.writeResult(w, http.StatusOK, pipe, err)
}

func (a *httpAPI) handleAddStage(w http.ResponseWriter, r *http.Request) {
	var input StageCreateInput
	if !decodeJSONBody(w, r, &input, false) {
		return
	}
	pipe, err := a.engine.addStage(r.Context(), r.PathValue("id"), input)
	a.writeResult(w, http.StatusCreated, pipe, err)
}

func (a *httpAPI) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var input RunStartInput
	if !decodeJSONBody(w, r, &input, true) {
		return
	}
	run, err := a.engine.startRun(r.Context(), r.PathValue("id"), input)
	a.writeResult(w, http.StatusCreated, run, err)
}

func (a *httpAPI) handleListRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := a.engine.listRuns(r.Context())
	a.writeResult(w, http.StatusOK, map[string]any{"runs": runs}, err)
}

func (a *httpAPI) handleGetRun(w http.ResponseWriter, r *http.Request) {
	run, err := a.engine.getRun(r.Context(), r.PathValue("id"))
	a.writeResult(w, http.StatusOK, run, err)
}

type actionInvokeRequest struct {
	Verb string         `json:"verb"`
	Args map[string]any `json:"args,omitempty"`
}

func (a *httpAPI) handleInvokeAction(w http.ResponseWriter, r *http.Request) {
	var req actionInvokeRequest
	if !decodeJSONBody(w, r, &req, false) {
		return
	}
	res, err := a.engine.invokeAction(r.Context(), req.Verb, req.Args)
	a.writeResult(w, http.StatusOK, res, err)
}

func (a *httpAPI) handleGetSpec(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, http.StatusOK, a.engine.spec())
}

func (a *httpAPI) handleUpdateElement(w http.ResponseWriter, r *http.Request) {
	var patch ElementPatch
	if !decodeJSONBody(w, r, &patch, false) {
		return
	}
	snap, err := a.engine.updateElement(r.PathValue("id"), patch)
	a.writeResult(w, http.StatusOK, snap, err)
}

type addElementPayload struct {
	ParentID    string            `json:"parentId"`
	Element     *ElementSpec      `json:"element,omitempty"`
	ID          string            `json:"id,omitempty"`
	Layer       string            `json:"layer,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	Label       string            `json:"label,omitempty"`
	Description string            `json:"description,omitempty"`
	Properties  map[string]any    `json:"properties,omitempty"`
	PropTypes   map[string]string `json:"propTypes,omitempty"`
	Behaviors   []BehaviorSpec    `json:"behaviors,omitempty"`
}

func (a *httpAPI) handleAddElement(w http.ResponseWriter, r *http.Request) {
	var payload addElementPayload
	if !decodeJSONBody(w, r, &payload, false) {
		return
	}
	var spec ElementSpec
	parentID := payload.ParentID
	if payload.Element != nil {
		spec = *payload.Element
		if parentID == "" {
			parentID = spec.ParentID
		}
	} else {
		spec = ElementSpec{
			ID:          payload.ID,
			ParentID:    payload.ParentID,
			Layer:       payload.Layer,
			Kind:        payload.Kind,
			Label:       payload.Label,
			Description: payload.Description,
			Properties:  payload.Properties,
			PropTypes:   payload.PropTypes,
			Behaviors:   payload.Behaviors,
		}
	}
	snap, err := a.engine.addElement(parentID, spec)
	a.writeResult(w, http.StatusCreated, snap, err)
}

func (a *httpAPI) handleRemoveElement(w http.ResponseWriter, r *http.Request) {
	snap, err := a.engine.removeElement(r.PathValue("id"))
	a.writeResult(w, http.StatusOK, snap, err)
}

func (a *httpAPI) handleResetSpec(w http.ResponseWriter, _ *http.Request) {
	snap, err := a.engine.resetSpec()
	a.writeResult(w, http.StatusOK, snap, err)
}

func (a *httpAPI) handleExportMap(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, a.engine.exportMarkdownMap())
}

func (a *httpAPI) handleGetTrace(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, http.StatusOK, map[string]any{"entries": a.engine.traceEntries()})
}

func (a *httpAPI) writeResult(w http.ResponseWriter, okStatus int, value any, err error) {
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSONResponse(w, okStatus, value)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any, allowEmpty bool) bool {
	if r.Body == nil {
		if allowEmpty {
			return true
		}
		writeJSONError(w, http.StatusBadRequest, "request body is required")
		return false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "failed to read request body")
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		if allowEmpty {
			return true
		}
		writeJSONError(w, http.StatusBadRequest, "request body is required")
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return false
	}
	return true
}

func writeMappedError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrUnavailable):
		writeJSONError(w, http.StatusNotImplemented, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSONResponse(w, status, map[string]string{"error": message})
}

func writeJSONResponse(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}
