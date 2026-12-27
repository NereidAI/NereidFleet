// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/nereidai/nereidfleet/internal/auth"
)

const sessionTTL = 8 * time.Hour

type authMeDTO struct {
	Sub               string   `json:"sub"`
	Email             string   `json:"email"`
	Name              string   `json:"name"`
	PreferredUsername string   `json:"preferred_username"`
	Roles             []string `json:"roles"`
	Mode              string   `json:"mode"`
}

func (s *Server) currentIdentity(r *http.Request) (auth.Identity, bool) {
	if s.authCfg.Mode != auth.ModeNS {
		return s.authCfg.LocalIdentity(), true
	}
	cookie, err := r.Cookie(auth.SessionCookie)
	if err != nil {
		return auth.Identity{}, false
	}
	return auth.ReadSession(s.authCfg.SessionSecret, cookie.Value, s.now())
}

// requestIsHTTPS detects TLS terminated either directly or at the ingress,
// including comma-separated X-Forwarded-Proto chains added by proxies.
func requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	for _, part := range strings.Split(r.Header.Get("X-Forwarded-Proto"), ",") {
		if strings.EqualFold(strings.TrimSpace(part), "https") {
			return true
		}
	}
	return false
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	to := auth.SafeRedirectTo(r.URL.Query().Get("to"))
	if s.authCfg.Mode != auth.ModeNS || s.authCfg.NSBaseURL == "" {
		http.Redirect(w, r, to, http.StatusFound) //nolint:gosec // G710: target validated by SafeRedirectTo as same-origin relative path
		return
	}
	http.Redirect(w, r, s.authCfg.EntryURL(to), http.StatusFound) //nolint:gosec // G710: URL built from configured NS base and validated relative path
}

func (s *Server) authNSCallback(w http.ResponseWriter, r *http.Request) {
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing ticket"})
		return
	}
	result, err := auth.VerifyTicket(r.Context(), s.authCfg, ticket)
	if err != nil {
		// Expired/consumed/unknown tickets bounce back to the NS entry
		// for a fresh ticket; never leak verification details to the browser.
		http.Redirect(w, r, s.authCfg.EntryURL("/"), http.StatusFound)
		return
	}
	identity := result.Identity
	token, err := auth.SignSession(s.authCfg.SessionSecret, identity, sessionTTL, s.now())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "session creation failed"})
		return
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: HttpOnly and SameSite set; Secure follows request TLS/ingress scheme for local dev
		Name:     auth.SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	to := auth.SafeRedirectTo(result.To)
	if to == "/" {
		to = auth.SafeRedirectTo(r.URL.Query().Get("to"))
	}
	http.Redirect(w, r, to, http.StatusFound) //nolint:gosec // G710: target validated by SafeRedirectTo as same-origin relative path
}

func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
	identity, ok := s.currentIdentity(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	roles := identity.Roles
	if roles == nil {
		roles = []string{}
	}
	writeJSON(w, http.StatusOK, authMeDTO{
		Sub:               identity.Sub,
		Email:             identity.Email,
		Name:              identity.Name,
		PreferredUsername: identity.PreferredUsername,
		Roles:             roles,
		Mode:              s.authCfg.Mode,
	})
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: HttpOnly and SameSite set; Secure follows request TLS/ingress scheme for local dev
		Name:     auth.SessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	if s.authCfg.Mode == auth.ModeNS && s.authCfg.NSBaseURL != "" {
		http.Redirect(w, r, s.authCfg.LogoutURL(), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}
