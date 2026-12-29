package v1

// Photo journal albums: public list and album page, staff add / edit / delete and photo uploads.

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/madhava-poojari/dashboard-api/internal/models"
	"github.com/madhava-poojari/dashboard-api/internal/store"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
)

const (
	ocMaxPhotos   = 50
	ocStackPhotos = 4 // how many photos the album list sends, for the stack of each album
)

// albumView is what the website receives: the album plus its cover and photo count.
type albumView struct {
	models.OCAlbum
	CoverURL   string `json:"cover_url"`
	PhotoCount int    `json:"photo_count"`
}

func (h *OutdoorHandler) view(a models.OCAlbum, withPhotos bool) albumView {
	v := albumView{OCAlbum: a, PhotoCount: len(a.Photos)}
	for i := range v.Photos {
		v.Photos[i].URL = h.media.url(v.Photos[i].URLSuffix)
		if i == 0 || v.Photos[i].ID == a.CoverPhotoID {
			v.CoverURL = v.Photos[i].URL
		}
	}
	if !withPhotos {
		v.Photos = nil
	}
	return v
}

// stackPhotos picks the photos shown on an album's stack: the cover on top, then the next ones.
func stackPhotos(v albumView) []models.OCPhoto {
	cover, rest := []models.OCPhoto{}, []models.OCPhoto{}
	for _, p := range v.Photos {
		if p.URL == v.CoverURL && len(cover) == 0 {
			cover = append(cover, p)
		} else {
			rest = append(rest, p)
		}
	}
	all := append(cover, rest...)
	return all[:min(len(all), ocStackPhotos)]
}

func (h *OutdoorHandler) listAlbums(w http.ResponseWriter, r *http.Request, includeEmpty bool) {
	albums, err := h.store.OCListAlbums(r.Context())
	if err != nil {
		ocFail(w, err)
		return
	}
	views := []albumView{}
	for _, a := range albums {
		if includeEmpty || len(a.Photos) > 0 { // visitors never see an album with no photos yet
			v := h.view(a, true)
			v.Photos = stackPhotos(v)
			views = append(views, v)
		}
	}
	ocOK(w, http.StatusOK, views)
}

func (h *OutdoorHandler) ListAlbums(w http.ResponseWriter, r *http.Request) {
	h.listAlbums(w, r, false)
}

func (h *OutdoorHandler) AdminListAlbums(w http.ResponseWriter, r *http.Request) {
	h.listAlbums(w, r, true)
}

func (h *OutdoorHandler) GetAlbum(w http.ResponseWriter, r *http.Request) {
	a, err := h.store.OCGetAlbum(r.Context(), "slug", chi.URLParam(r, "slug"))
	if err != nil {
		ocFail(w, err)
		return
	}
	if len(a.Photos) == 0 {
		ocError(w, http.StatusNotFound, "not found")
		return
	}
	ocOK(w, http.StatusOK, h.view(*a, true))
}

func (h *OutdoorHandler) AdminGetAlbum(w http.ResponseWriter, r *http.Request) {
	h.sendAlbum(w, r, http.StatusOK, chi.URLParam(r, "id"))
}

func (h *OutdoorHandler) sendAlbum(w http.ResponseWriter, r *http.Request, status int, id string) {
	a, err := h.store.OCGetAlbum(r.Context(), "id", id)
	if err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, status, h.view(*a, true))
}

type albumForm struct {
	Title        string `json:"title"`
	Date         string `json:"date"`
	Program      string `json:"program"`
	Description  string `json:"description"`
	CoverPhotoID string `json:"cover_photo_id"`
	Permission   bool   `json:"permission"`
}

func validateAlbum(f *albumForm) error {
	for _, t := range []struct {
		name     string
		value    *string
		required bool
		max      int
	}{
		{"title", &f.Title, true, 80},
		{"date", &f.Date, true, 10},
		{"program", &f.Program, false, 100},
		{"description", &f.Description, false, 300},
	} {
		if err := checkText(t.name, t.value, t.required, t.max); err != nil {
			return err
		}
	}
	if _, err := time.Parse(time.DateOnly, f.Date); err != nil {
		return errors.New("date is not a valid date")
	}
	// many photos show children, so staff must confirm each time they save
	if !f.Permission {
		return errors.New("confirm that you have permission to publish these photos")
	}
	return nil
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugify keeps only letters and digits, safe to put in an address.
func slugify(text, fallback string) string {
	if s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(text), "-"), "-"); s != "" {
		return s
	}
	return fallback
}

// albumSlug makes the address of an album, e.g. "hues-of-hampi-2026-12-1a2b".
func albumSlug(title, date string) string {
	base := slugify(title, "album")
	month := date
	if len(month) > 7 {
		month = month[:7]
	}
	return base + "-" + month + "-" + utils.RandomToken()[:4]
}

func (h *OutdoorHandler) CreateAlbum(w http.ResponseWriter, r *http.Request) {
	var f albumForm
	if !ocDecode(w, r, &f) {
		return
	}
	if err := validateAlbum(&f); err != nil {
		ocError(w, http.StatusBadRequest, err.Error())
		return
	}
	a := &models.OCAlbum{Slug: albumSlug(f.Title, f.Date), Title: f.Title, Date: f.Date, Program: f.Program, Description: f.Description}
	if err := h.store.OCCreateAlbum(r.Context(), a); err != nil {
		ocFail(w, err)
		return
	}
	h.sendAlbum(w, r, http.StatusCreated, a.ID)
}

func (h *OutdoorHandler) UpdateAlbum(w http.ResponseWriter, r *http.Request) {
	var f albumForm
	if !ocDecode(w, r, &f) {
		return
	}
	if err := validateAlbum(&f); err != nil {
		ocError(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := h.store.OCGetAlbum(r.Context(), "id", chi.URLParam(r, "id"))
	if err != nil {
		ocFail(w, err)
		return
	}
	cover := ""
	for _, p := range a.Photos {
		if p.ID == f.CoverPhotoID {
			cover = p.ID
		}
	}
	a.Title, a.Date, a.Program, a.Description, a.CoverPhotoID = f.Title, f.Date, f.Program, f.Description, cover
	if err := h.store.OCUpdateAlbum(r.Context(), a); err != nil {
		ocFail(w, err)
		return
	}
	h.sendAlbum(w, r, http.StatusOK, a.ID)
}

func (h *OutdoorHandler) DeleteAlbum(w http.ResponseWriter, r *http.Request) {
	a, err := h.store.OCGetAlbum(r.Context(), "id", chi.URLParam(r, "id"))
	if err != nil {
		ocFail(w, err)
		return
	}
	if err := h.store.OCDeleteAlbum(r.Context(), a.ID); err != nil {
		ocFail(w, err)
		return
	}
	for _, p := range a.Photos {
		h.media.remove(p.URLSuffix)
	}
	ocOK(w, http.StatusOK, nil)
}

// readPhoto takes the uploaded picture (form field "file") and cleans it.
// It answers the request itself when something is wrong.
func readPhoto(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, ocMaxUpload)
	file, _, err := r.FormFile("file")
	if err != nil {
		ocError(w, http.StatusBadRequest, "choose a photo up to 10 MB")
		return nil, false
	}
	defer file.Close()

	clean, err := cleanJPEG(file)
	if err != nil {
		ocError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return clean, true
}

// POST /outdoor/admin/albums/{id}/photos  (form field "file"): one photo per request.
func (h *OutdoorHandler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	a, err := h.store.OCGetAlbum(r.Context(), "id", chi.URLParam(r, "id"))
	if err != nil {
		ocFail(w, err)
		return
	}
	if len(a.Photos) >= ocMaxPhotos {
		ocError(w, http.StatusBadRequest, "an album can have up to 50 photos")
		return
	}
	clean, ok := readPhoto(w, r)
	if !ok {
		return
	}
	key, err := h.media.save("albums/"+a.ID, clean)
	if err != nil {
		ocFail(w, err)
		return
	}
	photo := &models.OCPhoto{AlbumID: a.ID, URLSuffix: key}
	if err := h.store.OCAddPhoto(r.Context(), photo, ocMaxPhotos); err != nil {
		h.media.remove(key) // don't leave a file that no album points to
		if errors.Is(err, store.ErrOCAlbumFull) {
			ocError(w, http.StatusBadRequest, "an album can have up to 50 photos")
			return
		}
		ocFail(w, err)
		return
	}
	photo.URL = h.media.url(key)
	ocOK(w, http.StatusCreated, photo)
}

func (h *OutdoorHandler) ReorderPhotos(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if !ocDecode(w, r, &req) {
		return
	}
	a, err := h.store.OCGetAlbum(r.Context(), "id", chi.URLParam(r, "id"))
	if err != nil {
		ocFail(w, err)
		return
	}
	// the list must be exactly this album's photos, each once
	left := map[string]bool{}
	for _, p := range a.Photos {
		left[p.ID] = true
	}
	for _, id := range req.IDs {
		if !left[id] {
			ocError(w, http.StatusBadRequest, "the photo list has changed, reload the page")
			return
		}
		delete(left, id)
	}
	if len(left) > 0 {
		ocError(w, http.StatusBadRequest, "the photo list has changed, reload the page")
		return
	}
	if err := h.store.OCReorderPhotos(r.Context(), a.ID, req.IDs); err != nil {
		ocFail(w, err)
		return
	}
	h.sendAlbum(w, r, http.StatusOK, a.ID)
}

func (h *OutdoorHandler) UpdatePhoto(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Caption string `json:"caption"`
	}
	if !ocDecode(w, r, &req) {
		return
	}
	if err := checkText("caption", &req.Caption, false, 80); err != nil {
		ocError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := h.store.OCGetPhoto(r.Context(), chi.URLParam(r, "photoID"))
	if err != nil {
		ocFail(w, err)
		return
	}
	if err := h.store.OCSetCaption(r.Context(), p.ID, req.Caption); err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusOK, nil)
}

func (h *OutdoorHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	p, err := h.store.OCGetPhoto(r.Context(), chi.URLParam(r, "photoID"))
	if err != nil {
		ocFail(w, err)
		return
	}
	if err := h.store.OCDeletePhoto(r.Context(), p.ID); err != nil {
		ocFail(w, err)
		return
	}
	h.media.remove(p.URLSuffix)
	ocOK(w, http.StatusOK, nil)
}
