package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/control"
)

// sessionCookie is the name of the opaque session cookie.
const sessionCookie = "fms_session"

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DeviceUUID  string `json:"device_uuid"`
	DeviceLabel string `json:"device_label"`
}

type loginRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DeviceUUID  string `json:"device_uuid"`
	DeviceLabel string `json:"device_label"`
}

type userDTO struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

func toUserDTO(u control.User) userDTO {
	return userDTO{ID: u.ID, Email: u.Email, Role: u.Role, Status: u.Status, CreatedAt: u.CreatedAt}
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	user, err := s.Auth.Register(r.Context(), req.Email, req.Password, req.DeviceUUID, req.DeviceLabel, clientIP(r))
	switch {
	case errors.Is(err, auth.ErrValidation):
		WriteError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, auth.ErrEmailTaken):
		WriteError(w, http.StatusConflict, "email already registered")
		return
	case err != nil:
		s.Log.Error("register failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	WriteJSON(w, http.StatusCreated, map[string]any{"user": toUserDTO(user)})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	res, err := s.Auth.Login(r.Context(), req.Email, req.Password, req.DeviceUUID, req.DeviceLabel, clientIP(r))
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		WriteError(w, http.StatusUnauthorized, "invalid email or password")
		return
	case errors.Is(err, auth.ErrUserDisabled):
		WriteError(w, http.StatusForbidden, "account disabled")
		return
	case err != nil:
		s.Log.Error("login failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	s.setSessionCookie(w, res.Token, res.ExpiresAt)
	WriteJSON(w, http.StatusOK, map[string]any{"user": toUserDTO(res.User)})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Auth.Logout(r.Context(), c.Value, clientIP(r)); err != nil {
			s.Log.Error("logout failed", "error", err)
			WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	s.clearSessionCookie(w)
	WriteJSON(w, http.StatusNoContent, nil)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.CurrentUser(r.Context())
	if !ok {
		WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"user": toUserDTO(user)})
}

// requireSession resolves the session cookie, attaches the principal and tenant
// handle to the request context, and rejects unauthenticated calls with 401.
func (s *Server) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		sc, err := s.Auth.Authenticate(r.Context(), c.Value)
		if errors.Is(err, auth.ErrSessionInvalid) || errors.Is(err, auth.ErrUserDisabled) {
			s.clearSessionCookie(w)
			WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			s.Log.Error("authenticate failed", "error", err)
			WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
		next(w, r.WithContext(auth.WithSession(r.Context(), sc)))
	}
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.Cfg.Env == config.EnvProduction,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.Cfg.Env == config.EnvProduction,
		SameSite: http.SameSiteLaxMode,
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func clientIP(r *http.Request) string {
	return r.RemoteAddr
}
