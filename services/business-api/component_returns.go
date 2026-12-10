package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

type componentReturnItem struct {
	assetComponent
	Outcome       *string `json:"outcome"`
	ResolvedAt    *string `json:"resolved_at"`
	ReceivedAt    *string `json:"received_at"`
	EffectiveDate *string `json:"effective_date"`
}

type componentReturns struct {
	WorkspaceID      string                `json:"workspace_id"`
	DraftID          string                `json:"draft_id"`
	CourierDateBasis string                `json:"courier_date_basis"`
	Items            []componentReturnItem `json:"items"`
}

func loadComponentReturns(ctx context.Context, tx *sql.Tx, ws, draft string) (componentReturns, custodyRow, error) {
	reply := componentReturns{WorkspaceID: ws, DraftID: draft}
	c := custodyRow{WorkspaceID: ws, RentalContractID: draft}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT c.id,c.asset_id,c.handed_out_at,c.status,
		COALESCE(s.courier_date_basis,'received'),COALESCE(p.items,'[]'::jsonb)
		FROM rental_custody c LEFT JOIN rental_custody_sets s USING(workspace_id,rental_contract_id,asset_id)
		LEFT JOIN asset_component_rosters p ON p.workspace_id=s.workspace_id AND p.asset_id=s.asset_id AND p.revision=s.roster_revision
		WHERE c.workspace_id=$1 AND c.rental_contract_id=$2`, ws, draft).Scan(&c.ID, &c.AssetID, &c.HandedOutAt, &c.Status, &reply.CourierDateBasis, &raw)
	if err != nil {
		return reply, c, err
	}
	if err = json.Unmarshal(raw, &reply.Items); err != nil || len(reply.Items) == 0 {
		return reply, c, err
	}
	byCode := make(map[string]*componentReturnItem, len(reply.Items))
	for i := range reply.Items {
		byCode[reply.Items[i].Code] = &reply.Items[i]
	}
	rows, err := tx.QueryContext(ctx, `SELECT i.code,r.outcome,r.resolved_at,r.received_at,r.effective_date::text
		FROM rental_component_receipt_items i JOIN rental_component_receipts r USING(workspace_id,rental_contract_id,client_request_id)
		WHERE i.workspace_id=$1 AND i.rental_contract_id=$2`, ws, draft)
	if err != nil {
		return reply, c, err
	}
	defer rows.Close()
	for rows.Next() {
		var code, outcome string
		var resolved time.Time
		var received sql.NullTime
		var date *string
		if err = rows.Scan(&code, &outcome, &resolved, &received, &date); err != nil {
			return reply, c, err
		}
		item := byCode[code]
		if item == nil {
			return reply, c, errors.New("receipt references a missing set component")
		}
		stamp := formatRentalTimeUTC(resolved)
		item.Outcome, item.ResolvedAt, item.EffectiveDate = &outcome, &stamp, date
		if received.Valid {
			stamp := formatRentalTimeUTC(received.Time)
			item.ReceivedAt = &stamp
		}
	}
	return reply, c, rows.Err()
}

type componentReceipt struct {
	Codes       []string
	Method      string
	Outcome     string
	CourierDate *string
	Key         string
}

func readComponentReceipt(w http.ResponseWriter, r *http.Request) (componentReceipt, bool) {
	var want componentReceipt
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !validIdempotencyKey(keys[0]) {
		writeError(w, http.StatusBadRequest, "header Idempotency-Key tidak valid")
		return want, false
	}
	want.Key = keys[0]
	var raw struct {
		Codes       []string        `json:"item_codes"`
		Method      json.RawMessage `json:"method"`
		Outcome     json.RawMessage `json:"outcome"`
		CourierDate json.RawMessage `json:"courier_handover_date"`
	}
	bad := func() (componentReceipt, bool) {
		writeError(w, http.StatusBadRequest, "data pengembalian komponen tidak valid")
		return want, false
	}
	if err := decodeStrictJSON(w, r, &raw); err != nil || len(raw.Codes) == 0 || len(raw.Codes) > maxComponents {
		return bad()
	}
	want.Codes = raw.Codes
	slices.Sort(want.Codes)
	for i, c := range want.Codes {
		if !componentCode.MatchString(c) || (i > 0 && want.Codes[i-1] == c) {
			return bad()
		}
	}
	if raw.Outcome == nil {
		want.Outcome = "returned"
	} else if json.Unmarshal(raw.Outcome, &want.Outcome) != nil {
		return bad()
	}
	if want.Outcome != "returned" && want.Outcome != "damaged" && want.Outcome != "lost" {
		return bad()
	}
	if raw.Method == nil && want.Outcome == "lost" {
		want.Method = "pickup"
	} else if raw.Method == nil || json.Unmarshal(raw.Method, &want.Method) != nil {
		return bad()
	}
	if want.Method != "pickup" && want.Method != "shipping" || (want.Outcome == "lost" && want.Method != "pickup") {
		return bad()
	}
	if raw.CourierDate != nil {
		var date string
		if want.Method != "shipping" || json.Unmarshal(raw.CourierDate, &date) != nil {
			return bad()
		}
		if parsed, err := time.Parse(time.DateOnly, date); err != nil || parsed.Year() < 1 {
			return bad()
		}
		want.CourierDate = &date
	}
	return want, true
}

// The set stays out until every component is resolved. Losing any part
// makes the set unavailable, including when other parts came back damaged.
func closedSetOutcome(items []componentReturnItem) string {
	outcome := "returned"
	for _, item := range items {
		if item.Outcome == nil {
			return ""
		}
		if *item.Outcome == "lost" {
			outcome = "lost"
		} else if *item.Outcome == "damaged" && outcome == "returned" {
			outcome = "damaged"
		}
	}
	return outcome
}

func (s *server) handleComponentReturns(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var want componentReceipt
	if r.Method == http.MethodPost {
		var ok bool
		want, ok = readComponentReceipt(w, r)
		if !ok {
			return
		}
	}
	tx, ws, draft, subject := s.componentTx(w, r, "draft_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, http.StatusInternalServerError, "pengembalian komponen gagal diproses") }
	reply, c, err := loadComponentReturns(r.Context(), tx, ws, draft)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "custody tidak ditemukan")
		return
	}
	if err != nil {
		fail()
		return
	}
	if want.Key != "" {
		if len(reply.Items) == 0 {
			writeError(w, http.StatusConflict, "unit ini menggunakan pengembalian utuh")
			return
		}
		var replay bool
		err = tx.QueryRowContext(r.Context(), `SELECT rental_contract_id=$3 AND method=$4 AND outcome=$5
			AND courier_handover_date IS NOT DISTINCT FROM $6::date AND item_codes=$7::text[]
			FROM rental_component_receipts WHERE workspace_id=$1 AND client_request_id=$2`,
			ws, want.Key, draft, want.Method, want.Outcome, want.CourierDate, want.Codes).Scan(&replay)
		switch {
		case err == sql.ErrNoRows:
			var legacy bool
			if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM rental_custody WHERE workspace_id=$1 AND return_client_request_id=$2)`, ws, want.Key).Scan(&legacy); err != nil {
				fail()
				return
			}
			if legacy {
				writeError(w, http.StatusConflict, "kunci idempotency sudah dipakai untuk permintaan yang berbeda")
				return
			}
			if c.Status != "out" {
				writeError(w, http.StatusConflict, terminalMessage(c.Status))
				return
			}
			updated, ok := recordComponentReceipt(w, r, tx, c, subject, want, reply)
			if !ok {
				return
			}
			reply = updated
		case err != nil:
			fail()
			return
		case !replay:
			writeError(w, http.StatusConflict, "kunci idempotency sudah dipakai untuk permintaan yang berbeda")
			return
		}
	}
	if err = tx.Commit(); err != nil {
		fail()
		return
	}
	writeJSON(w, http.StatusOK, reply)
}

func recordComponentReceipt(w http.ResponseWriter, r *http.Request, tx *sql.Tx, c custodyRow, subject string, want componentReceipt, reply componentReturns) (componentReturns, bool) {
	state := make(map[string]*string, len(reply.Items))
	for _, item := range reply.Items {
		state[item.Code] = item.Outcome
	}
	for _, code := range want.Codes {
		outcome, exists := state[code]
		if !exists {
			writeError(w, http.StatusBadRequest, "kode tidak terdaftar pada set yang diserahkan")
			return reply, false
		}
		if outcome != nil {
			writeError(w, http.StatusConflict, "komponen sudah diselesaikan")
			return reply, false
		}
	}
	fail := func() (componentReturns, bool) {
		writeError(w, http.StatusInternalServerError, "pengembalian komponen gagal dicatat")
		return reply, false
	}
	var at time.Time
	var today, handedOut string
	err := tx.QueryRowContext(r.Context(), `SELECT stamp,(stamp AT TIME ZONE 'Asia/Jakarta')::date::text,
		($1::timestamptz AT TIME ZONE 'Asia/Jakarta')::date::text FROM (SELECT clock_timestamp() AS stamp) t`, c.HandedOutAt).Scan(&at, &today, &handedOut)
	if err != nil {
		return fail()
	}
	if want.CourierDate != nil && (*want.CourierDate < handedOut || *want.CourierDate > today) {
		writeError(w, http.StatusBadRequest, "tanggal kurir harus antara tanggal serah terima dan penerimaan")
		return reply, false
	}
	var effective *string
	var received *time.Time
	if want.Outcome != "lost" {
		received, effective = &at, &today
		if want.Method == "shipping" && reply.CourierDateBasis == "dispatched" {
			if want.CourierDate == nil {
				writeError(w, http.StatusBadRequest, "tanggal penyerahan ke kurir wajib diisi")
				return reply, false
			}
			effective = want.CourierDate
		}
	}
	_, err = tx.ExecContext(r.Context(), `INSERT INTO rental_component_receipts
		(workspace_id,rental_contract_id,client_request_id,item_codes,outcome,method,courier_handover_date,resolved_at,received_at,recorded_by,effective_date)
		VALUES ($1,$2,$3,$4::text[],$5,$6,$7::date,$8,$9,$10,$11::date)`,
		c.WorkspaceID, c.RentalContractID, want.Key, want.Codes, want.Outcome, want.Method, want.CourierDate, at, received, subject, effective)
	if err != nil {
		return fail()
	}
	reply, _, err = loadComponentReturns(r.Context(), tx, c.WorkspaceID, c.RentalContractID)
	if err != nil {
		return fail()
	}
	if outcome := closedSetOutcome(reply.Items); outcome != "" {
		n, err := updateCustodyResolution(tx, c, outcome, at, subject, want.Key)
		if err != nil || n != 1 {
			return fail()
		}
		if !recordCustodyResolution(w, tx, c, subject, outcome, at) {
			return reply, false
		}
	}
	return reply, true
}
