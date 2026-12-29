package v1

// Events for the Outdoor Classroom calendar: public list, staff add / edit / delete.

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"encoding/json"

	"github.com/go-chi/chi/v5"
	"github.com/madhava-poojari/dashboard-api/internal/models"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
)

func (h *OutdoorHandler) ListEvents(w http.ResponseWriter, r *http.Request) {
	events, err := h.store.OCListEvents(r.Context())
	if err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusOK, events)
}

// readEvent reads and checks the event form. It answers the request itself when something is wrong.
func (h *OutdoorHandler) readEvent(w http.ResponseWriter, r *http.Request) (*models.OCEvent, bool) {
	var e models.OCEvent
	if !ocDecode(w, r, &e) {
		return nil, false
	}
	slugs, categories, err := h.catalogueKeys(r)
	if err != nil {
		ocFail(w, err)
		return nil, false
	}
	if err := validateEvent(&e, slugs, categories); err != nil {
		ocError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return &e, true
}

// catalogueKeys returns the program slugs and the category keys the website knows.
func (h *OutdoorHandler) catalogueKeys(r *http.Request) (map[string]bool, map[string]bool, error) {
	data, err := h.store.OCContent(r.Context(), "programs")
	if err != nil {
		return nil, nil, err
	}
	var catalogue struct {
		Categories map[string]json.RawMessage `json:"categories"`
		Programs   []struct {
			Slug string `json:"slug"`
		} `json:"programs"`
	}
	if err := json.Unmarshal([]byte(data), &catalogue); err != nil {
		return nil, nil, err
	}
	slugs, categories := map[string]bool{}, map[string]bool{}
	for _, p := range catalogue.Programs {
		slugs[p.Slug] = true
	}
	for key := range catalogue.Categories {
		categories[key] = true
	}
	return slugs, categories, nil
}

// POST /outdoor/admin/event-pictures (form field "file") → { url } to save with an event.
// shortcut: pictures no event uses any more stay in storage (duplicated events share them); add a cleanup if space matters.
func (h *OutdoorHandler) UploadEventPicture(w http.ResponseWriter, r *http.Request) {
	clean, ok := readPhoto(w, r)
	if !ok {
		return
	}
	key, err := h.media.save("events", clean)
	if err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusCreated, map[string]string{"url": h.media.url(key)})
}

// a picture uploaded here and kept on disk has a path instead of an https address
var uploadedPicture = regexp.MustCompile("^" + ocMediaPrefix + `outdoor/events/\d+\.jpg$`)

func (h *OutdoorHandler) CreateEvent(w http.ResponseWriter, r *http.Request) {
	e, ok := h.readEvent(w, r)
	if !ok {
		return
	}
	e.ID = fmt.Sprintf("%s-%s-%s", slugify(e.Program, "event"), strings.ReplaceAll(e.Start, "-", ""), utils.RandomToken()[:6])
	if err := h.store.OCCreateEvent(r.Context(), e); err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusCreated, e)
}

func (h *OutdoorHandler) UpdateEvent(w http.ResponseWriter, r *http.Request) {
	e, ok := h.readEvent(w, r)
	if !ok {
		return
	}
	e.ID = chi.URLParam(r, "id") // the id never changes: links to the event depend on it
	if err := h.store.OCUpdateEvent(r.Context(), e); err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusOK, e)
}

func (h *OutdoorHandler) DeleteEvent(w http.ResponseWriter, r *http.Request) {
	if err := h.store.OCDeleteEvent(r.Context(), chi.URLParam(r, "id")); err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusOK, nil)
}

// validateEvent trims the text fields and checks every rule of the admin form.
func validateEvent(e *models.OCEvent, programs, categories map[string]bool) error {
	texts := []struct {
		name     string
		value    *string
		required bool
		max      int
	}{
		{"program", &e.Program, true, 100},
		{"title", &e.Title, true, 120},
		{"start date", &e.Start, true, 10},
		{"end date", &e.End, false, 10},
		{"city", &e.City, true, 80},
		{"venue", &e.Venue, true, 160},
		{"age group", &e.Age, true, 60},
		{"price note", &e.PriceNote, false, 160},
		{"departure", &e.Departure, false, 100},
		{"return", &e.Return, false, 100},
		{"includes", &e.Includes, true, 200},
		{"payment", &e.Payment, true, 20},
		{"payment link", &e.PaymentLink, false, 500},
		{"photo link", &e.Image, false, 500},
	}
	for _, t := range texts {
		if err := checkText(t.name, t.value, t.required, t.max); err != nil {
			return err
		}
	}
	if programs[e.Program] {
		e.Category = "" // a catalogue program brings its own category
	} else if !categories[e.Category] {
		return errors.New("choose a category for the new program")
	}
	start, err := time.Parse(time.DateOnly, e.Start)
	if err != nil {
		return errors.New("start date is not a valid date")
	}
	if e.End != "" {
		end, err := time.Parse(time.DateOnly, e.End)
		if err != nil {
			return errors.New("end date is not a valid date")
		}
		if end.Before(start) {
			return errors.New("end date is before the start date")
		}
	}
	if e.Price < 0 || e.Price > 10_000_000 {
		return errors.New("price must be 0 or more")
	}
	if e.SeatsTotal < 1 || e.SeatsTotal > 10_000 {
		return errors.New("total seats must be 1 or more")
	}
	if e.SeatsLeft < 0 || e.SeatsLeft > e.SeatsTotal {
		return errors.New("seats left must be between 0 and total seats")
	}
	if e.Payment != "razorpay" && e.Payment != "upi" {
		return errors.New("payment must be razorpay or upi")
	}
	// only https links: anything else (e.g. "javascript:") could run code in a visitor's browser
	for _, link := range []string{e.PaymentLink, e.Image} {
		if link == "" || (link == e.Image && uploadedPicture.MatchString(link)) {
			continue
		}
		if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("links must start with https://")
		}
	}
	return nil
}

func checkText(name string, value *string, required bool, max int) error {
	*value = strings.TrimSpace(*value)
	if required && *value == "" {
		return fmt.Errorf("%s is required", name)
	}
	if utf8.RuneCountInString(*value) > max {
		return fmt.Errorf("%s is too long (up to %d characters)", name, max)
	}
	if strings.ContainsRune(*value, 0) {
		return fmt.Errorf("%s contains an invalid character", name)
	}
	return nil
}
