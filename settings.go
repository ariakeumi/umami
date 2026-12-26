package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
	"modernc.org/sqlite"
)

func (a *app) settings(w http.ResponseWriter, r *http.Request, user string) {
	var data []byte
	err := a.db.QueryRowContext(r.Context(), a.db.jsonSQL(`select json_build_object('id',user_id,'username',username,'role',role,
 'users',case when role='admin' then (select json_agg(json_build_object('id',user_id,'username',username,'role',role) order by username) from "user" where deleted_at is null) end,
 'retention', (select json_object_agg(website_id,value) from website join app_setting on key='lite.retention.'||cast(website_id as text) where user_id=$1 and team_id is null and deleted_at is null))
 from "user" where user_id=$1 and deleted_at is null`), user).Scan(&data)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, 200, json.RawMessage(data))
}

type change struct {
	ID, Name, Domain, Username, Current, Password, Role string
	Days                                                int
}

func (a *app) modify(w http.ResponseWriter, r *http.Request, user string) {
	var in change
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	action := r.PathValue("action")
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	in.Name = strings.TrimSpace(in.Name)
	in.Domain = strings.TrimSpace(in.Domain)
	if (in.ID != "" || action == "role" || action == "retention" || action == "delete-site") && uuid.Validate(in.ID) != nil {
		w.WriteHeader(400)
		return
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	var role, hash string
	err = tx.QueryRowContext(ctx, `select role,password from "user" where user_id=$1 and deleted_at is null`+a.db.query(" for update", ""), user).Scan(&role, &hash)
	if err != nil {
		fail(w, err)
		return
	}
	admin := role == "admin"
	if action == "account" || action == "add-user" || action == "role" || action == "retention" {
		if action != "account" && !admin {
			w.WriteHeader(403)
			return
		}
		if !a.auth.allowLogin() {
			w.WriteHeader(429)
			return
		}
		if len(in.Current) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
			w.WriteHeader(403)
			return
		}
	}
	if action == "account" || action == "add-user" {
		if in.Username == "" || utf8.RuneCountInString(in.Username) > 255 || strings.ContainsAny(in.Username, " \t\r\n") {
			w.WriteHeader(400)
			return
		}
		if action == "add-user" || in.Password != "" {
			if utf8.RuneCountInString(in.Password) < 10 || len(in.Password) > 72 {
				w.WriteHeader(400)
				return
			}
			b, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if e != nil {
				w.WriteHeader(400)
				return
			}
			hash = string(b)
		}
	}
	if action == "role" || action == "add-user" {
		if in.Role != "admin" && in.Role != "user" && in.Role != "view-only" {
			w.WriteHeader(400)
			return
		}
	}
	var result sql.Result
	switch action {
	case "account":
		result, err = tx.ExecContext(ctx, `update "user" set username=$2,password=$3,updated_at=current_timestamp where user_id=$1`, user, in.Username, hash)
	case "add-user":
		result, err = tx.ExecContext(ctx, `insert into "user"(user_id,username,password,role,updated_at) values($1,$2,$3,$4,current_timestamp)`, uuid.NewString(), in.Username, hash, in.Role)
	case "role":
		result, err = tx.ExecContext(ctx, `update "user" set role=$2,updated_at=current_timestamp where user_id=$1 and user_id<>$3 and deleted_at is null`, in.ID, in.Role, user)
	case "site", "delete-site":
		if !admin && role != "user" {
			w.WriteHeader(403)
			return
		}
		if action == "delete-site" {
			result, err = tx.ExecContext(ctx, `update website set deleted_at=current_timestamp,updated_at=current_timestamp where user_id=$1 and website_id=$2 and team_id is null and deleted_at is null`, user, in.ID)
		} else {
			if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 || utf8.RuneCountInString(in.Domain) > 500 || strings.ContainsAny(in.Domain, " /?#\t\n\r") {
				w.WriteHeader(400)
				return
			}
			if in.ID == "" {
				result, err = tx.ExecContext(ctx, `insert into website(website_id,user_id,created_by,name,domain,updated_at) values($1,$2,$2,$3,nullif($4,''),current_timestamp)`, uuid.NewString(), user, in.Name, in.Domain)
			} else {
				result, err = tx.ExecContext(ctx, `update website set name=$3,domain=nullif($4,''),updated_at=current_timestamp where user_id=$1 and website_id=$2 and team_id is null and deleted_at is null`, user, in.ID, in.Name, in.Domain)
			}
		}
	case "retention":
		if in.Days != 0 && in.Days != 90 && in.Days != 180 && in.Days != 365 {
			w.WriteHeader(400)
			return
		}
		result, err = tx.ExecContext(ctx, `insert into app_setting(key,value) select 'lite.retention.'||cast(website_id as text),cast(cast($3 as integer) as text)`+owned+` and website_id=$2 on conflict(key) do update set value=excluded.value`, user, in.ID, in.Days)
	default:
		w.WriteHeader(404)
		return
	}
	if err == nil {
		n, e := result.RowsAffected()
		if e != nil {
			fail(w, e)
			return
		}
		if n != 1 {
			w.WriteHeader(404)
			return
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		var e *pgconn.PgError
		var se *sqlite.Error
		if errors.As(err, &e) && e.Code == "23505" || errors.As(err, &se) && se.Code() == 2067 {
			w.WriteHeader(409)
			return
		}
		fail(w, err)
		return
	}
	if action == "account" {
		a.logout(w, r)
		return
	}
	w.WriteHeader(204)
}

// Clean only explicitly enrolled personal sites still owned by an administrator.
func (a *app) prune(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	siteColumn := "website_id"
	if a.db.integerIDs {
		siteColumn = "site_key"
	}
	rows, err := tx.QueryContext(ctx, `select cast(`+siteColumn+` as text),cast(value as integer) from website w join "user" u using(user_id)
 join app_setting on key='lite.retention.'||cast(website_id as text)
 where value in ('90','180','365') and w.team_id is null and w.deleted_at is null and u.role='admin' and u.deleted_at is null`+a.db.query(" for update of app_setting skip locked", ""))
	if err != nil {
		return err
	}
	type rule struct {
		Site string
		Days int
	}
	defer rows.Close()
	var rules []rule
	for rows.Next() {
		var v rule
		if err = rows.Scan(&v.Site, &v.Days); err != nil {
			return err
		}
		rules = append(rules, v)
	}
	err = rows.Err()
	if err != nil {
		return err
	}
	for _, rule := range rules {
		cutoff := time.Now().UTC().AddDate(0, 0, -rule.Days)
		for _, statement := range []string{
			`delete from event_data where website_id=$1 and website_event_id in (select event_id from website_event where website_id=$1 and created_at<$2)`,
			`delete from website_event where website_id=$1 and created_at<$2`,
			`delete from session_data where website_id=$1 and created_at<$2`,
			`delete from session_link where website_id=$1 and created_at<$2`,
			`delete from session as s where website_id=$1 and created_at<$2 and not exists(select 1 from website_event where session_id=s.session_id) and not exists(select 1 from session_data where session_id=s.session_id)`,
		} {
			result, err := tx.ExecContext(ctx, statement, rule.Site, a.db.timestamp(cutoff))
			if err != nil {
				return err
			}
			if a.db.integerIDs && strings.HasPrefix(statement, "delete from website_event") {
				if n, _ := result.RowsAffected(); n > 0 {
					if _, err = tx.ExecContext(ctx, "delete from visit where visit_id not in (select visit_id from website_event)"); err != nil {
						return err
					}
				}
			}
		}
	}
	return tx.Commit()
}
