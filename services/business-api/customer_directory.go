package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

type customerContact struct {
	WhatsApp string `json:"whatsapp"`
	Email    string `json:"email"`
	Address  string `json:"address"`
}

func compactPhone(s string) string {
	return strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(s)
}

func (c *customerContact) validate() string {
	c.WhatsApp = compactPhone(strings.TrimSpace(c.WhatsApp))
	c.Email = strings.TrimSpace(c.Email)
	c.Address = strings.TrimSpace(strings.ReplaceAll(c.Address, "\r\n", "\n"))
	if c.WhatsApp != "" && !profilePhone.MatchString(c.WhatsApp) {
		return "Isi nomor WhatsApp dengan 8 sampai 15 angka."
	}
	if c.Email != "" {
		a, err := mail.ParseAddress(c.Email)
		if len(c.Email) > 254 || err != nil || a.Address != c.Email || validateEmail(c.Email) != nil {
			return "Periksa alamat email pelanggan."
		}
	}
	if utf8.RuneCountInString(c.Address) > 500 || strings.IndexFunc(c.Address, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0 {
		return "Periksa alamat pelanggan. Maksimal 500 karakter."
	}
	return ""
}

func (s *server) saveCustomerContact(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("customer")
	var body struct {
		Revision                 *string `json:"revision"`
		WhatsApp, Email, Address *string
	}
	if !isValidUUID(id) || r.URL.RawQuery != "" || decodeStrictJSON(w, r, &body) != nil || body.Revision == nil || body.WhatsApp == nil || body.Email == nil || body.Address == nil {
		writeError(w, 400, "Periksa kelengkapan kontak pelanggan.")
		return
	}
	c := customerContact{*body.WhatsApp, *body.Email, *body.Address}
	if msg := c.validate(); msg != "" {
		writeError(w, 400, msg)
		return
	}
	tx, ws, actor := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "Kontak pelanggan belum dapat disimpan.") }
	if lockWorkspace(tx, ws) != nil {
		fail()
		return
	}
	allowed, err := s.hasPermission(tx, ws, actor, "manage_business_data")
	if err != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, 403, "Anda tidak dapat mengubah kontak pelanggan.")
		return
	}
	var revision string
	if *body.Revision == "" {
		err = tx.QueryRowContext(r.Context(), `INSERT INTO customer_contacts(workspace_id,customer_id,whatsapp,email,address)
 SELECT workspace_id,id,$3,$4,$5 FROM parties WHERE workspace_id=$1 AND id=$2
 ON CONFLICT DO NOTHING RETURNING revision`, ws, id, c.WhatsApp, c.Email, c.Address).Scan(&revision)
	} else {
		err = tx.QueryRowContext(r.Context(), `UPDATE customer_contacts SET whatsapp=$3,email=$4,address=$5,revision=gen_random_uuid()
 WHERE workspace_id=$1 AND customer_id=$2 AND revision::text=$6 RETURNING revision`, ws, id, c.WhatsApp, c.Email, c.Address, *body.Revision).Scan(&revision)
	}
	if err == sql.ErrNoRows {
		writeError(w, 409, "Data pelanggan berubah. Muat ulang profil sebelum menyimpan.")
		return
	}
	if err != nil || writeBusinessAudit(tx, ws, actor, "customer_contact_updated", "customer", id, "{}") != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]string{"revision": revision, "whatsapp": c.WhatsApp, "email": c.Email, "address": c.Address})
}

// Keep search terms in the request body and contacts out of the general picker.
func (s *server) searchCustomers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	limit, offset, ok := parsePagination(r)
	export := strings.HasSuffix(r.URL.Path, "/export")
	if export {
		// Larger, contact-free batches avoid hundreds of round trips for Excel.
		limit = 5000
		if r.URL.Query().Has("limit") {
			ok = false
		}
	}
	var body struct {
		Search string `json:"search"`
		Filter string `json:"filter"`
	}
	if !ok || decodeStrictJSON(w, r, &body) != nil || utf8.RuneCountInString(body.Search) > 200 || strings.ContainsRune(body.Search, 0) {
		writeError(w, 400, "Periksa kata pencarian dan halaman.")
		return
	}
	body.Search = strings.TrimSpace(body.Search)
	tx, ws, actor := s.workspaceAccessTx(w, r, true)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "Pencarian pelanggan belum berhasil.") }
	manage, err := s.hasPermission(tx, ws, actor, "manage_business_data")
	if err != nil {
		fail()
		return
	}
	var adjust, rental bool
	if tx.QueryRow("SELECT app.can_adjust_deposit($1),app.can_assess_damage($1)", ws).Scan(&adjust, &rental) != nil {
		fail()
		return
	}
	finance := false
	if rental {
		msg, err := financeGuard(tx, ws)
		if err != nil {
			fail()
			return
		}
		finance = msg == ""
	}
	switch body.Filter {
	case "", "all":
	case "contact", "no_contact":
		if !manage {
			writeError(w, 403, "Anda tidak dapat melihat kontak pelanggan.")
			return
		}
	case "outstanding", "overdue", "pending":
		if !finance {
			writeError(w, 403, "Filter tagihan memerlukan akses pengelola serta Persewaan dan Keuangan aktif.")
			return
		}
	default:
		writeError(w, 400, "Filter pelanggan tidak dikenal.")
		return
	}
	cte := `WITH balances AS (SELECT null::uuid AS customer_id,0::numeric AS due,0::numeric AS overdue,false AS pending WHERE false)`
	if finance {
		cte = rentalReceivablesSQL + `, balances AS (
 SELECT customer_id,sum(due) AS due,coalesce(sum(due) FILTER(WHERE matured),0) AS overdue,bool_or(pending) AS pending
 FROM bills GROUP BY customer_id)`
	}
	result := ` SELECT coalesce(json_agg(to_jsonb(m)||jsonb_build_object('deposit_minor',app.customer_deposit_balance($1,m.id,'IDR')::text)
 ORDER BY m.created_at,m.id),'[]') FROM matches m`
	if export {
		result = `, deposits AS (
 SELECT customer_id,sum(delta_minor) AS balance FROM customer_deposit_movements
 WHERE workspace_id=$1 AND currency='IDR' GROUP BY customer_id)
 SELECT coalesce(json_agg(json_build_object('id',m.id,'workspace_id',m.workspace_id,'display_name',m.display_name,
 'deposit_minor',coalesce(d.balance,0)::text,'due_minor',m.due_minor,'overdue_minor',m.overdue_minor,'pending',m.pending)
 ORDER BY m.created_at,m.id),'[]') FROM matches m LEFT JOIN deposits d ON d.customer_id=m.id`
	}
	var items json.RawMessage
	err = tx.QueryRowContext(r.Context(), cte+`, matches AS (
 SELECT p.id,p.workspace_id,p.display_name,p.created_at,c.whatsapp,c.email,
 coalesce(b.due,0)::text AS due_minor,coalesce(b.overdue,0)::text AS overdue_minor,coalesce(b.pending,false) AS pending
 FROM parties p LEFT JOIN customer_contacts c ON c.workspace_id=p.workspace_id AND c.customer_id=p.id
 LEFT JOIN balances b ON b.customer_id=p.id
 WHERE p.workspace_id=$1 AND ($2='' OR strpos(lower(p.display_name),lower($2))>0
 OR strpos(lower(c.email),lower($2))>0 OR strpos(lower(c.address),lower($2))>0
 OR ($3<>'' AND (strpos(c.whatsapp,$3)>0 OR strpos(regexp_replace(c.whatsapp,'^[+]?628','08'),regexp_replace($3,'^[+]?628','08'))=1)))
 AND CASE $4 WHEN 'contact' THEN coalesce(c.whatsapp||c.email||c.address,'')<>''
 WHEN 'no_contact' THEN coalesce(c.whatsapp||c.email||c.address,'')=''
 WHEN 'overdue' THEN b.overdue>0 WHEN 'outstanding' THEN b.due>0 WHEN 'pending' THEN b.pending ELSE true END
 ORDER BY p.created_at,p.id LIMIT $5 OFFSET $6)`+result, ws, body.Search, compactPhone(body.Search), body.Filter, limit, offset).Scan(&items)
	if err != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "can_manage": manage, "can_adjust_deposit": adjust, "can_view_bills": finance})
}
