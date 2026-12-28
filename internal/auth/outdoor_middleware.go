package auth

// Login check for Outdoor Classroom staff routes. It looks only in oc_admins,
// so a chess dashboard token is rejected here, and an Outdoor Classroom token is
// rejected by AuthMiddleware (its id is not in "users").

import (
	"net/http"
	"strings"

	"github.com/madhava-poojari/dashboard-api/internal/models"
	"github.com/madhava-poojari/dashboard-api/internal/store"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
)

func OutdoorAdminMiddleware(s *store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if ok {
				claims, err := ParseAndValidateToken(s.Cfg, token)
				if err == nil && claims.Role == models.OCRoleAdmin {
					if _, err := s.OCAdminByID(r.Context(), claims.UserID); err == nil {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			utils.WriteJSONResponse(w, http.StatusUnauthorized, false, "please log in", nil, nil)
		})
	}
}
