package main

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

type exchangeOption struct {
	Draft    string `json:"replacement_draft"`
	Hold     string `json:"replacement_hold"`
	Name     string `json:"item_name"`
	Serial   string `json:"serial"`
	OldPrice string `json:"old_price"`
	NewPrice string `json:"new_price"`
	Currency string `json:"currency"`
}

func (s *server) handleRentalExchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	tx, ws, draft, _ := s.componentTx(w, r, "draft_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "penukaran belum dapat dipastikan") }
	if r.Method == http.MethodGet {
		rows, err := tx.QueryContext(r.Context(), `SELECT draft,hold,item_name,serial,old_price::text,new_price::text,currency
            FROM app.exchange_options($1,$2,statement_timestamp()) ORDER BY item_name,serial,hold`, ws, draft)
		if err != nil {
			fail()
			return
		}
		defer rows.Close()
		options := []exchangeOption{}
		for rows.Next() {
			var opt exchangeOption
			if rows.Scan(&opt.Draft, &opt.Hold, &opt.Name, &opt.Serial, &opt.OldPrice, &opt.NewPrice, &opt.Currency) != nil {
				fail()
				return
			}
			options = append(options, opt)
		}
		if rows.Err() != nil {
			fail()
			return
		}
		writeJSON(w, 200, options)
		return
	}
	var body struct {
		Draft string `json:"replacement_draft"`
		Hold  string `json:"replacement_hold"`
	}
	if decodeStrictJSON(w, r, &body) != nil || !isValidUUID(body.Draft) || !isValidUUID(body.Hold) || body.Draft == draft {
		writeError(w, 400, "pilihan pengganti tidak valid")
		return
	}
	var allowed bool
	if err := tx.QueryRowContext(r.Context(), `SELECT app.can_manage_rental_settings($1)`, ws).Scan(&allowed); err != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, 403, "penukaran memerlukan akses pemilik dan fitur persewaan aktif")
		return
	}
	var current, hold string
	err := tx.QueryRowContext(r.Context(), `SELECT replacement_draft,replacement_hold FROM rental_exchanges WHERE workspace_id=$1 AND original_draft=$2`, ws, draft).Scan(&current, &hold)
	if err == nil {
		if current != body.Draft || hold != body.Hold {
			writeError(w, 409, "barang sudah ditukar")
			return
		}
	} else if err == sql.ErrNoRows {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO rental_exchanges(workspace_id,original_draft,replacement_draft,replacement_hold) VALUES ($1,$2,$3,$4)`, ws, draft, body.Draft, body.Hold)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "P0001" || pg.Code == "23505") {
			writeError(w, 409, "unit pengganti sudah tidak tersedia")
			return
		}
	}
	if err != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, body)
}
