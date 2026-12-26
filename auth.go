package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionLifetime = 365 * 24 * time.Hour

type session struct {
	user, hash string
	expires    time.Time
}
type sessions struct {
	sync.Mutex
	tokens   map[string]session
	since    time.Time
	attempts int
}

// Recheck password changes, account deletion and MFA policies on every request.
func (db *database) account() string {
	const base = `select cast(u.user_id as text),u.password from "user" u
where u.deleted_at is null and not u.two_factor_required
and not exists(select 1 from app_setting where key='twoFactorRequiredGlobal' and value='true')`
	if db.sqlite {
		return base
	}
	return base + `
and not exists(select 1 from two_factor_auth where user_id=u.user_id and is_enabled)
and not exists(select 1 from team_user tu join team t using(team_id) where tu.user_id=u.user_id and t.two_factor_required)`
}

func (s *sessions) allowLogin() bool {
	s.Lock()
	defer s.Unlock()
	if time.Since(s.since) > time.Minute {
		s.attempts = 0
		s.since = time.Now()
	}
	s.attempts++
	return s.attempts <= 15
}

// Seeded by prisma/migrations/01_init. Changing it requires the original administration flow.
const defaultPasswordHash = "$2b$10$BUli0c.muyCW1ErNJc3jL.vFRFtFJWrT8/GcR4A.sUdCznaXiqFXa"

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&in) != nil || len(in.Password) > 72 {
		w.WriteHeader(400)
		return
	}
	if !a.auth.allowLogin() {
		w.WriteHeader(429)
		return
	}
	var user, hash string
	err := a.db.QueryRowContext(r.Context(), a.db.account()+" and u.username=$1", strings.ToLower(in.Username)).Scan(&user, &hash)
	if err != nil || hash == defaultPasswordHash || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		w.WriteHeader(401)
		return
	}
	var buf [32]byte
	rand.Read(buf[:])
	token := hex.EncodeToString(buf[:])
	a.auth.Lock()
	if a.auth.tokens == nil {
		a.auth.tokens = make(map[string]session)
	}
	for k, v := range a.auth.tokens {
		if time.Now().After(v.expires) {
			delete(a.auth.tokens, k)
		}
	}
	a.auth.tokens[token] = session{user, hash, time.Now().Add(sessionLifetime)}
	a.auth.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "lite_session", Value: token, Path: "/api", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || os.Getenv("SECURE_COOKIE") == "1", MaxAge: int(sessionLifetime / time.Second)})
	reply(w, 200, map[string]string{"username": in.Username})
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie("lite_session"); e == nil {
		a.auth.Lock()
		delete(a.auth.tokens, c.Value)
		a.auth.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: "lite_session", Path: "/api", HttpOnly: true, MaxAge: -1})
	w.WriteHeader(204)
}

func (a *app) authorized(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("lite_session")
		if err != nil {
			w.WriteHeader(401)
			return
		}
		a.auth.Lock()
		s := a.auth.tokens[c.Value]
		a.auth.Unlock()
		if time.Now().After(s.expires) {
			w.WriteHeader(401)
			return
		}
		var id, hash string
		err = a.db.QueryRowContext(r.Context(), a.db.account()+" and u.user_id=$1", s.user).Scan(&id, &hash)
		if err != nil && err != sql.ErrNoRows {
			log.Printf("session lookup failed: %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if err == sql.ErrNoRows || hash != s.hash {
			w.WriteHeader(401)
			return
		}
		next(w, r, id)
	}
}

const owned = " from website where user_id=$1 and team_id is null and deleted_at is null"

func (a *app) websites(w http.ResponseWriter, r *http.Request, user string) {
	var result []byte
	err := a.db.QueryRowContext(r.Context(), a.db.jsonSQL(`select json_build_object('data',coalesce(json_agg(json_build_object('id',website_id,'name',name,'domain',domain) order by name),'[]'),'count',count(*))`+owned), user).Scan(&result)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, 200, json.RawMessage(result))
}
