package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"strings"
)

const minAdminPassword = 12

type ctxKey int

const actorKey ctxKey = 0

// adminAuth protects the dashboard and /metrics with HTTP Basic auth and blocks
// cross-origin writes. The agent API has its own authentication and /healthz is
// public.
func adminAuth(user, password string, next http.Handler) (http.Handler, error) {
	if len(password) < minAdminPassword {
		return nil, errors.New("GBACKUP_ADMIN_PASSWORD must be set (at least 12 characters)")
	}
	wantUser := sha256.Sum256([]byte(user))
	wantPass := sha256.Sum256([]byte(password))
	protected := http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/agent/") || strings.HasPrefix(r.URL.Path, "/api/v1/") ||
			r.URL.Path == "/install.sh" || strings.HasPrefix(r.URL.Path, "/install/") {
			next.ServeHTTP(w, r)
			return
		}
		u, p, ok := r.BasicAuth()
		gotUser, gotPass := sha256.Sum256([]byte(u)), sha256.Sum256([]byte(p))
		match := subtle.ConstantTimeCompare(gotUser[:], wantUser[:]) & subtle.ConstantTimeCompare(gotPass[:], wantPass[:])
		if !ok || match != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="GBackup Hub", charset="UTF-8"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		protected.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey, u)))
	}), nil
}

func actor(r *http.Request) string {
	if a, _ := r.Context().Value(actorKey).(string); a != "" {
		return a
	}
	return "admin"
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// withID answers 404 for a malformed {id} instead of passing it to PostgreSQL.
func withID(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !uuidRe.MatchString(r.PathValue("id")) {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

// withAPIID is the JSON API variant: a malformed {id} returns the standard
// error envelope with a 404 status.
func withAPIID(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !uuidRe.MatchString(r.PathValue("id")) {
			writeAPIError(w, apiNotFound("not found"))
			return
		}
		h(w, r)
	}
}

// sanitize strips NUL bytes and invalid UTF-8 from every string in an
// agent-supplied value. PostgreSQL rejects both, which would fail the whole
// sync or lose a command result.
func sanitize[T any](v *T) { sanitizeValue(reflect.ValueOf(v).Elem()) }

func cleanString(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "")
}

func sanitizeValue(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() {
			v.SetString(cleanString(v.String()))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			sanitizeValue(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				sanitizeValue(v.Field(i))
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			sanitizeValue(v.Index(i))
		}
	case reflect.Interface:
		if !v.IsNil() && v.CanSet() {
			c := reflect.New(v.Elem().Type()).Elem()
			c.Set(v.Elem())
			sanitizeValue(c)
			v.Set(c)
		}
	case reflect.Map:
		if v.IsNil() || !v.CanSet() {
			return
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			k := reflect.New(v.Type().Key()).Elem()
			k.Set(it.Key())
			sanitizeValue(k)
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(it.Value())
			sanitizeValue(e)
			out.SetMapIndex(k, e)
		}
		v.Set(out)
	}
}
