package api

import (
	"context"
	"net/http"

	"face-biometrics-backend/internal/auth"
	"face-biometrics-backend/internal/domain"
)

type contextKey string

const (
	userContextKey    contextKey = "user"
	sessionContextKey contextKey = "session"
)

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.SessionCookieName)
		if err != nil || cookie.Value == "" {
			s.respondError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}

		session, err := s.authMgr.GetSession(r.Context(), cookie.Value)
		if err != nil {
			s.respondError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}

		user, err := s.userStore.GetUserByID(r.Context(), session.UserID)
		if err != nil || user == nil {
			s.respondError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}

		ctx := context.WithValue(r.Context(), userContextKey, user)
		ctx = context.WithValue(ctx, sessionContextKey, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// csrfMiddleware validates CSRF tokens on state-changing requests.
func (s *Server) csrfMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			session, ok := r.Context().Value(sessionContextKey).(*auth.Session)
			if !ok {
				s.respondError(w, http.StatusForbidden, "missing session for csrf check")
				return
			}

			token := r.Header.Get("X-CSRF-Token")
			if token == "" {
				s.respondError(w, http.StatusForbidden, "missing csrf token")
				return
			}

			if token != session.CSRFToken {
				s.respondError(w, http.StatusForbidden, "invalid csrf token")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireRole(roles ...domain.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user := r.Context().Value(userContextKey).(*domain.User)
			for _, role := range roles {
				if user.Role == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			s.respondError(w, http.StatusForbidden, "forbidden")
		})
	}
}

func corsMiddleware(allowedOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-CSRF-Token")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
