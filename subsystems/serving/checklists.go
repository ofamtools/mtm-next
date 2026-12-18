package serving

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/values"
)

type checklistHTTP struct {
	service  *checklists.Checklists
	notFound error
}

func (h checklistHTTP) handler(fallback http.Handler) http.Handler {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /checklist/{id}", h.show)
	routes.HandleFunc("POST /checklist/{id}/items", h.add)
	routes.HandleFunc("POST /checklist/{id}/items/{itemID}/toggle", h.toggle)
	routes.HandleFunc("POST /checklist/{id}/items/{itemID}", h.edit)

	protected := http.NewCrossOriginProtection().Handler(routes)
	mux := http.NewServeMux()
	mux.HandleFunc("/checklist/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "Accept")
		protected.ServeHTTP(w, r)
	})
	mux.Handle("/", fallback)
	return mux
}

func (h checklistHTTP) show(w http.ResponseWriter, r *http.Request) {
	checklist, err := h.open(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if acceptsChecklistJSON(r) {
		writeJSON(w, http.StatusOK, checklistJSON(checklist))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, checklist.ToLiveHTML(checklistURL(checklist.Ref().ID)))
}

func (h checklistHTTP) add(w http.ResponseWriter, r *http.Request) {
	var input checklistItemAdd
	if !readChecklistItem(w, r, &input.checklistItemEdit, &input) {
		return
	}
	title := ""
	if input.Title != nil {
		title = *input.Title
	}
	checklist, err := h.open(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	itemStatus := ""
	if input.ItemStatus != nil {
		itemStatus = *input.ItemStatus
	}
	_, item, err := checklist.AddItem(checklists.ItemSpec{
		Title: title, Assignee: input.Assignee, Notes: input.Notes,
		Checked: input.Checked != nil && *input.Checked, ItemStatus: itemStatus,
	})
	h.writeMutation(w, r, http.StatusCreated, item, err)
}

func (h checklistHTTP) toggle(w http.ResponseWriter, r *http.Request) {
	checklist, err := h.open(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	item, ok := checklist.Item(r.PathValue("itemID"))
	if !ok {
		h.writeError(w, r, checklists.ErrItemNotFound)
		return
	}
	item, err = item.Toggle()
	h.writeMutation(w, r, http.StatusOK, item, err)
}

func (h checklistHTTP) edit(w http.ResponseWriter, r *http.Request) {
	var input checklistItemEdit
	if !readChecklistItem(w, r, &input, nil) {
		return
	}
	if input.Title == nil && input.Checked == nil && input.ItemStatus == nil {
		checklistHTTPError(w, r, http.StatusBadRequest, "Supply a title or status")
		return
	}
	checklist, err := h.open(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var item checklists.ChecklistItem
	if input.Title != nil || input.Checked != nil {
		item, err = checklist.EditItem(r.PathValue("itemID"), input.Title, input.Checked)
		if err != nil {
			h.writeMutation(w, r, http.StatusOK, item, err)
			return
		}
	}
	if input.ItemStatus != nil {
		if item.ID() == "" {
			var ok bool
			item, ok = checklist.Item(r.PathValue("itemID"))
			if !ok {
				h.writeError(w, r, checklists.ErrItemNotFound)
				return
			}
		}
		item, err = item.SetStatus(*input.ItemStatus)
	}
	h.writeMutation(w, r, http.StatusOK, item, err)
}

func (h checklistHTTP) open(r *http.Request) (checklists.Checklist, error) {
	return h.service.Open(values.Ref{Kind: checklists.Kind, ID: r.PathValue("id")})
}

type checklistItemEdit struct {
	Title      *string `json:"title"`
	Label      *string `json:"label"`
	Checked    *bool   `json:"checked"`
	Status     *string `json:"status"`
	ItemStatus *string `json:"itemStatus"`
}

type checklistItemAdd struct {
	checklistItemEdit
	Assignee string `json:"assignee"`
	Notes    string `json:"notes"`
}

func (input *checklistItemEdit) normalize() error {
	if input.Label != nil {
		if input.Title != nil && *input.Title != *input.Label {
			return fmt.Errorf("title and label disagree")
		}
		input.Title = input.Label
	}
	if input.Status != nil {
		status := *input.Status
		if status != "done" && status != "pending" {
			return fmt.Errorf("status must be done or pending")
		}
		checked := status == "done"
		if input.Checked != nil && *input.Checked != checked {
			return fmt.Errorf("checked and status disagree")
		}
		input.Checked = &checked
	}
	return nil
}

func readChecklistItem(w http.ResponseWriter, r *http.Request, input *checklistItemEdit, add *checklistItemAdd) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var err error
	switch media {
	case "application/json":
		if add == nil {
			err = decodeJSONObject(w, r, input)
		} else {
			err = decodeJSONObject(w, r, add)
		}
	case "application/x-www-form-urlencoded":
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		err = r.ParseForm()
		input.Title = formValue(r.PostForm, "title")
		input.Label = formValue(r.PostForm, "label")
		input.Status = formValue(r.PostForm, "status")
		if add != nil {
			add.Assignee = r.PostForm.Get("assignee")
			add.Notes = r.PostForm.Get("notes")
		}
	default:
		checklistHTTPError(w, r, http.StatusUnsupportedMediaType, "Expected JSON or form data")
		return false
	}
	if err == nil {
		err = input.normalize()
	}
	if err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		checklistHTTPError(w, r, status, err.Error())
	}
	return err == nil
}

func formValue(form url.Values, key string) *string {
	if !form.Has(key) {
		return nil
	}
	value := form.Get(key)
	return &value
}

func acceptsChecklistJSON(r *http.Request) bool {
	for _, header := range r.Header.Values("Accept") {
		for _, entry := range strings.Split(header, ",") {
			media, params, err := mime.ParseMediaType(entry)
			if err != nil || media != "application/json" {
				continue
			}
			q, _ := strconv.ParseFloat(params["q"], 64)
			if params["q"] == "" || q > 0 {
				return true
			}
		}
	}
	return false
}

func checklistURL(id string) string { return "/checklist/" + url.PathEscape(id) }

func (h checklistHTTP) writeMutation(w http.ResponseWriter, r *http.Request, status int, item checklists.ChecklistItem, err error) {
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if acceptsChecklistJSON(r) {
		writeJSON(w, status, checklistItemJSON(item))
		return
	}
	http.Redirect(w, r, checklistURL(r.PathValue("id")), http.StatusSeeOther)
}

func (h checklistHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, h.notFound) || errors.Is(err, checklists.ErrItemNotFound) {
		checklistHTTPError(w, r, http.StatusNotFound, err.Error())
		return
	}
	checklistHTTPError(w, r, http.StatusInternalServerError, "Unable to access the checklist")
}

func checklistHTTPError(w http.ResponseWriter, r *http.Request, status int, message string) {
	if acceptsChecklistJSON(r) {
		writeJSON(w, status, values.Map{"error": message})
		return
	}
	http.Error(w, message, status)
}
