package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	ua "github.com/mileusna/useragent"
)

type payload struct {
	Website, Hostname, Language, Screen, Referrer, Title, URL, Tag, ID, Name string
	Data                                                                     map[string]any
	LCP, INP, CLS, FCP, TTFB                                                 *float64
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\x00", "")
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n])
	}
	return s
}
func optional(s string, n int) any {
	if s == "" {
		return nil
	}
	return clip(s, n)
}

func hash(s string) string     { h := sha512.Sum512([]byte(s)); return hex.EncodeToString(h[:]) }
func stamp(t time.Time) string { return t.UTC().Format(http.TimeFormat) }
func salt(t time.Time) string {
	rotation := strings.TrimSpace(os.Getenv("SALT_ROTATION"))
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	switch strings.ToLower(rotation) {
	case "", "month", "monthly":
		day = day.AddDate(0, 0, 1-day.Day())
	case "week", "weekly":
		day = day.AddDate(0, 0, -int(day.Weekday()))
	case "day", "daily":
	default:
		return hash(rotation)
	}
	return hash(stamp(day))
}

// Match the tracker server's SHA512 + UUIDv5 derivation. No raw IP is persisted.
func (a *app) derive(s string) string {
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(hash(s+hash(a.secret)))).String()
}

type visit struct {
	Session, Visit string
	Issued         int64
}

func (a *app) sign(s string) string {
	mac := hmac.New(sha256.New, []byte(a.secret))
	mac.Write([]byte("visit:" + s))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (a *app) cached(token string) visit {
	body, sig, ok := strings.Cut(token, ".")
	var v visit
	if ok && len(body) < 512 && hmac.Equal([]byte(sig), []byte(a.sign(body))) {
		b, _ := base64.RawURLEncoding.DecodeString(body)
		if json.Unmarshal(b, &v) == nil {
			return v
		}
	}
	return visit{}
}
func (db *database) publicID(id string) any {
	if !db.compact {
		return id
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return nil
	}
	return u[:]
}

func (a *app) token(v visit) string {
	b, _ := json.Marshal(v)
	body := base64.RawURLEncoding.EncodeToString(b)
	return body + "." + a.sign(body)
}
func clientIP(r *http.Request) net.IP {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if os.Getenv("TRUST_REAL_IP") == "1" {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			return ip
		}
	}
	return net.ParseIP(host)
}
func (a *app) location(ip net.IP) (string, string, string) {
	if a.geo == nil {
		return "", "", ""
	}
	city, err := a.geo.City(ip)
	if err != nil {
		return "", "", ""
	}
	country := city.Country.IsoCode
	region := ""
	if len(city.Subdivisions) > 0 {
		region = country + "-" + city.Subdivisions[0].IsoCode
	}
	return country, region, city.City.Names["en"]
}
func (a *app) collect(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	if origin := r.Header.Get("Origin"); origin != "" {
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Vary", "Origin")
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	h.Set("Access-Control-Allow-Headers", "content-type,x-umami-cache,x-umami-website-id,x-umami-hostname")
	h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var in struct {
		Type    string
		Payload payload
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&in) != nil {
		w.WriteHeader(400)
		return
	}
	p := in.Payload
	site, err := uuid.Parse(p.Website)
	if err != nil || len(p.ID) > 200 || len(r.UserAgent()) > 2048 {
		w.WriteHeader(400)
		return
	}
	p.Website = site.String()
	if in.Type != "event" && in.Type != "identify" && in.Type != "performance" {
		w.WriteHeader(400)
		return
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	for _, m := range []*float64{p.LCP, p.INP, p.FCP, p.TTFB, p.CLS} {
		if m != nil && (*m < 0 || *m > 99999999) {
			w.WriteHeader(400)
			return
		}
	}
	if p.CLS != nil && *p.CLS >= 999999 {
		w.WriteHeader(400)
		return
	}
	if p.Hostname == "" {
		p.Hostname = u.Hostname()
	}
	properties := map[string]any{}
	if !flatten(properties, "", p.Data, 0) {
		w.WriteHeader(400)
		return
	}
	agent := ua.Parse(r.UserAgent())
	if agent.Bot && os.Getenv("ALLOW_BOTS") != "1" {
		reply(w, 200, map[string]bool{"disabled": true})
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	var allowed bool
	if err = tx.QueryRowContext(ctx, "select exists(select 1 from website where website_id=$1 and deleted_at is null and team_id is null)", p.Website).Scan(&allowed); err != nil {
		fail(w, err)
		return
	}
	if !allowed {
		w.WriteHeader(404)
		return
	}
	now := time.Now()
	ip := clientIP(r)
	base := p.Website + ip.String() + r.UserAgent() + salt(now)
	sid := a.derive(base + p.ID)
	sessionCol := "session_id"
	if a.db.integerIDs {
		sessionCol = "public_id"
		if err = tx.QueryRowContext(ctx, "select site_key from website where website_id=$1", p.Website).Scan(&p.Website); err != nil {
			fail(w, err)
			return
		}
	}
	old := a.cached(r.Header.Get("X-Umami-Cache"))
	// Claim a cached anonymous session only once, even for concurrent identities.
	if p.ID != "" && old.Session == a.derive(base) {
		result, e := tx.ExecContext(ctx, `update session set distinct_id=$1 where `+sessionCol+`=$2 and website_id=$3 and (distinct_id is null or distinct_id=$1)`, clip(p.ID, 50), a.db.publicID(old.Session), p.Website)
		if e != nil {
			fail(w, e)
			return
		}
		if n, _ := result.RowsAffected(); n == 1 {
			sid = old.Session
		}
	}
	v := old
	if v.Session != sid || now.Unix()-v.Issued > 1800 {
		hour := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())
		v = visit{sid, a.derive(sid + hash(stamp(hour))), now.Unix()}
	}
	country, region, city := a.location(ip)
	device := "desktop"
	width, _, _ := strings.Cut(p.Screen, "x")
	if n, e := strconv.Atoi(width); e == nil && n > 0 && n <= 1920 {
		device = "laptop"
	}
	if agent.Tablet {
		device = "tablet"
	} else if agent.Mobile {
		device = "mobile"
	}
	_, err = tx.ExecContext(ctx, `insert into session(`+sessionCol+`,website_id,browser,os,device,screen,language,country,region,city,distinct_id)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) on conflict(`+sessionCol+`) do nothing`,
		a.db.publicID(sid), p.Website, optional(agent.Name, 20), optional(agent.OS, 20), device, optional(p.Screen, 11), optional(p.Language, 35), optional(country, 2), optional(region, 20), optional(city, 50), optional(p.ID, 50))
	if err != nil {
		fail(w, err)
		return
	}
	stored := v
	if a.db.integerIDs {
		if err = tx.QueryRowContext(ctx, "select session_id from session where public_id=$1 and website_id=$2", a.db.publicID(sid), p.Website).Scan(&stored.Session); err != nil {
			fail(w, err)
			return
		}
	}
	eventID := ""
	if in.Type == "identify" {
		if p.ID != "" {
			_, err = tx.ExecContext(ctx, `insert into session_link(website_id,session_id,distinct_id) values($1,$2,$3) on conflict do nothing`, p.Website, stored.Session, clip(p.ID, 50))
		}
	} else {
		if a.db.integerIDs {
			_, err = tx.ExecContext(ctx, "insert into visit(public_id) values($1) on conflict do nothing", a.db.publicID(v.Visit))
			if err == nil {
				err = tx.QueryRowContext(ctx, "select visit_id from visit where public_id=$1", a.db.publicID(v.Visit)).Scan(&stored.Visit)
			}
			if err != nil {
				fail(w, err)
				return
			}
		} else {
			eventID = uuid.NewString()
		}
		err = insertEvent(ctx, tx, p, u, stored, &eventID, in.Type)
	}
	if err == nil {
		err = saveProperties(ctx, tx, p, stored.Session, eventID, properties)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, 200, map[string]string{"sessionId": sid, "visitId": v.Visit, "cache": a.token(v)})
}

func domain(host string) string {
	u, e := url.Parse("https://" + host)
	if e != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
func insertEvent(ctx context.Context, tx *sql.Tx, p payload, u *url.URL, v visit, id *string, kind string) error {
	path := u.Path
	if path == "" {
		path = "/"
	} else if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if u.Fragment != "" {
		path += "#" + u.Fragment
	}
	var ref, pathRef, queryRef string
	if r, e := url.Parse(p.Referrer); e == nil && p.Referrer != "" {
		ref = domain(r.Hostname())
		if ref == domain(p.Hostname) {
			ref = ""
		}
		pathRef = r.Path
		queryRef = r.RawQuery
	}
	typ := 1
	if kind == "performance" {
		typ = 5
	} else if p.Name != "" {
		typ = 2
	}
	q := u.Query()
	args := []any{*id, p.Website, v.Session, v.Visit, typ, clip(path, 500), optional(u.RawQuery, 500), optional(p.Title, 500), optional(p.Hostname, 100), optional(ref, 500), optional(pathRef, 500), optional(queryRef, 500), optional(p.Name, 50), optional(p.Tag, 50), p.LCP, p.INP, p.CLS, p.FCP, p.TTFB}
	for _, k := range []string{"utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term", "gclid", "fbclid", "msclkid", "ttclid", "li_fat_id", "twclid"} {
		args = append(args, optional(q.Get(k), 255))
	}
	query := `insert into website_event(event_id,website_id,session_id,visit_id,event_type,url_path,url_query,page_title,hostname,referrer_domain,referrer_path,referrer_query,event_name,tag,lcp,inp,cls,fcp,ttfb,utm_source,utm_medium,utm_campaign,utm_content,utm_term,gclid,fbclid,msclkid,ttclid,li_fat_id,twclid)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30)`
	if *id == "" {
		args[0] = nil
		return tx.QueryRowContext(ctx, query+" returning event_id", args...).Scan(id)
	}
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}

func flatten(dst map[string]any, prefix string, data map[string]any, depth int) bool {
	if depth > 10 {
		return false
	}
	for k, v := range data {
		key := prefix + k
		if key == "" || utf8.RuneCountInString(key) > 500 || strings.ContainsRune(key, 0) {
			return false
		}
		if sub, ok := v.(map[string]any); ok {
			if !flatten(dst, key+".", sub, depth+1) {
				return false
			}
			continue
		}
		if _, dup := dst[key]; dup || len(dst) >= 50 {
			return false
		}
		if n, ok := v.(float64); ok && (n >= 1e15 || n <= -1e15) {
			return false
		}
		dst[key] = v
	}
	return true
}

func saveProperties(ctx context.Context, tx *sql.Tx, p payload, sid, eventID string, props map[string]any) error {
	if len(props) == 0 {
		return nil
	}
	var err error
	for key, value := range props {
		var number, date any
		text := fmt.Sprint(value)
		kind := 1
		switch x := value.(type) {
		case float64:
			kind = 2
			number = x
			text = fmt.Sprintf("%.4f", x)
		case bool:
			kind = 3
		case string:
			if t, e := time.Parse(time.RFC3339, x); e == nil {
				kind = 4
				date = t
				text = t.UTC().Format("2006-01-02T15:04:05.000Z")
			}
		default:
			kind = 5
			b, _ := json.Marshal(x)
			text = string(b)
		}
		var stored any = clip(text, 500)
		if kind == 5 && utf8.RuneCountInString(text) > 500 {
			stored = nil
		}
		if eventID != "" {
			_, err = tx.ExecContext(ctx, `insert into event_data(event_data_id,website_id,website_event_id,data_key,string_value,number_value,date_value,data_type)
 values($1,$2,$3,$4,$5,$6,$7,$8)`, uuid.NewString(), p.Website, eventID, key, stored, number, date, kind)
		} else {
			_, err = tx.ExecContext(ctx, `insert into session_data(session_data_id,website_id,session_id,data_key,string_value,number_value,date_value,data_type,distinct_id)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9)
 on conflict(session_id,data_key) do update set string_value=excluded.string_value,number_value=excluded.number_value,date_value=excluded.date_value,data_type=excluded.data_type,distinct_id=excluded.distinct_id,created_at=excluded.created_at`, uuid.NewString(), p.Website, sid, key, stored, number, date, kind, optional(p.ID, 50))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
