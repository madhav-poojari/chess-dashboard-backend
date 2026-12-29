package v1

// Outdoor Classroom API: everything under /api/v1/outdoor.
// Reading is public; anything that changes data needs an Outdoor Classroom staff login.

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/madhava-poojari/dashboard-api/internal/auth"
	"github.com/madhava-poojari/dashboard-api/internal/config"
	"github.com/madhava-poojari/dashboard-api/internal/store"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
	"gorm.io/gorm"
)

type OutdoorHandler struct {
	cfg     *config.Config
	store   *store.Store
	media   *outdoorMedia
	limiter *loginLimiter
}

func (a *API) outdoorRoutes() {
	h := &OutdoorHandler{cfg: a.cfg, store: a.store, media: newOutdoorMedia(a.cfg), limiter: newLoginLimiter()}

	a.router.Route("/outdoor", func(r chi.Router) {
		r.Options("/*", func(w http.ResponseWriter, r *http.Request) {})

		// public
		r.Get("/content/{name}", h.GetContent)
		r.Get("/events", h.ListEvents)
		r.Get("/albums", h.ListAlbums)
		r.Get("/albums/{slug}", h.GetAlbum)
		r.Get("/media/*", h.media.ServeHTTP)

		// staff login
		r.Post("/auth/login", h.Login)
		r.Post("/auth/refresh", h.Refresh)
		r.Post("/auth/logout", h.Logout)

		// staff only
		r.Route("/admin", func(r chi.Router) {
			r.Use(auth.OutdoorAdminMiddleware(a.store))

			r.Post("/events", h.CreateEvent)
			r.Put("/events/{id}", h.UpdateEvent)
			r.Delete("/events/{id}", h.DeleteEvent)
			r.Post("/event-pictures", h.UploadEventPicture)

			r.Get("/albums", h.AdminListAlbums)
			r.Post("/albums", h.CreateAlbum)
			r.Get("/albums/{id}", h.AdminGetAlbum)
			r.Put("/albums/{id}", h.UpdateAlbum)
			r.Delete("/albums/{id}", h.DeleteAlbum)
			r.Post("/albums/{id}/photos", h.UploadPhoto)
			r.Put("/albums/{id}/order", h.ReorderPhotos)
			r.Patch("/photos/{photoID}", h.UpdatePhoto)
			r.Delete("/photos/{photoID}", h.DeletePhoto)
		})
	})
}

func ocOK(w http.ResponseWriter, status int, data any) {
	utils.WriteJSONResponse(w, status, true, "success", data, nil)
}

func ocError(w http.ResponseWriter, status int, message string) {
	utils.WriteJSONResponse(w, status, false, message, nil, nil)
}

// ocFail answers a database error. Details go to the log, never to the visitor.
func ocFail(w http.ResponseWriter, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		ocError(w, http.StatusNotFound, "not found")
		return
	}
	log.Printf("outdoor: %v", err)
	ocError(w, http.StatusInternalServerError, "something went wrong")
}

// ocDecode reads a small JSON request body.
func ocDecode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(into); err != nil {
		ocError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

// GET /outdoor/content/{name} → the program catalogue ("programs") or a page's wording ("page-home"…).
func (h *OutdoorHandler) GetContent(w http.ResponseWriter, r *http.Request) {
	data, err := h.store.OCContent(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		ocFail(w, err)
		return
	}
	ocOK(w, http.StatusOK, json.RawMessage(data))
}
