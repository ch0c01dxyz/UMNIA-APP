package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *server) expenseTx(w http.ResponseWriter, r *http.Request) (*sql.Tx, string, string) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return nil, "", ""
	}
	ws := strings.ToLower(r.PathValue("id"))
	if !isValidUUID(ws) {
		writeError(w, 400, "Usaha tidak valid.")
		return nil, "", ""
	}
	tx, _, ok := s.paymentOpenTx(w, actor, ws)
	if !ok {
		return nil, "", ""
	}
	if !requirePaymentOwner(w, tx, ws, actor) {
		tx.Rollback()
		return nil, "", ""
	}
	return tx, ws, actor
}

// A zero revision amount disables the limit without removing its history.
func (s *server) handleFinanceBudget(w http.ResponseWriter, r *http.Request) {
	key, ok := paymentKey(w, r)
	if !ok {
		return
	}
	var in struct {
		Month    string `json:"month"`
		Amount   string `json:"amount_minor"`
		Revision *int   `json:"revision"`
	}
	if !isValidUUID(key) || r.URL.RawQuery != "" || decodeStrictJSON(w, r, &in) != nil {
		writeError(w, 400, "Permintaan anggaran tidak valid.")
		return
	}
	month, e := time.Parse("2006-01", in.Month)
	amount, a := strconv.ParseInt(in.Amount, 10, 64)
	if e != nil || month.Year() == 0 || a != nil || amount < 0 || strconv.FormatInt(amount, 10) != in.Amount || in.Revision == nil || *in.Revision < 0 || *in.Revision >= 2147483647 {
		writeError(w, 400, "Periksa bulan dan jumlah anggaran dalam rupiah.")
		return
	}
	tx, ws, actor := s.expenseTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var id string
	var same bool
	err := tx.QueryRow(`SELECT id,period=$3::date AND amount_minor=$4 AND revision=$5 FROM finance_budgets WHERE workspace_id=$1 AND request_key=$2`, ws, key, in.Month+"-01", amount, *in.Revision+1).Scan(&id, &same)
	status := 200
	if errors.Is(err, sql.ErrNoRows) {
		status = 201
		err = tx.QueryRow(`INSERT INTO finance_budgets(workspace_id,request_key,recorded_by,period,amount_minor,revision)
 SELECT $1,$2,$3,$4::date,$5,$6::integer+1 WHERE $6=coalesce((SELECT max(revision) FROM finance_budgets WHERE workspace_id=$1 AND period=$4::date),0)
 ON CONFLICT DO NOTHING RETURNING id`, ws, key, actor, in.Month+"-01", amount, *in.Revision).Scan(&id)
		if err == nil {
			err = writeBusinessAudit(tx, ws, actor, "finance_budget_set", "finance_budget", id, `{"currency":"IDR"}`)
		}
	}
	if errors.Is(err, sql.ErrNoRows) || (err == nil && status == 200 && !same) {
		writeError(w, 409, "Anggaran sudah berubah. Perbarui laporan sebelum menyimpan kembali.")
		return
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Anggaran belum dapat disimpan.")
		return
	}
	writeJSON(w, status, map[string]string{"id": id})
}

func (s *server) handleExpense(w http.ResponseWriter, r *http.Request) {
	key, ok := paymentKey(w, r)
	if !ok {
		return
	}
	var in struct {
		Category        string `json:"category"`
		DueDate         string `json:"due_date"`
		Party           string `json:"party"`
		Kind            string `json:"kind"`
		ApprovedBalance string `json:"approved_balance"`
		Amount          string `json:"amount_minor"`
		Reason          string `json:"reason"`
		Reverses        string `json:"reverses_id"`
	}
	if !isValidUUID(key) || r.URL.RawQuery != "" || decodeStrictJSON(w, r, &in) != nil {
		writeError(w, 400, "Permintaan pengeluaran tidak valid.")
		return
	}
	if in.Kind == "" {
		in.Kind = "expense"
	}
	switch in.Kind {
	case "expense", "capital", "borrow", "repay", "lend", "collect":
	default:
		writeError(w, 400, "Jenis transaksi tidak valid.")
		return
	}
	if in.Category != "" {
		if in.Kind != "expense" || in.Reverses != "" || !slices.Contains([]string{"supplies", "transport", "utilities", "maintenance", "rent", "wages", "marketing", "other"}, in.Category) {
			writeError(w, 400, "Pilih kategori pengeluaran yang tersedia.")
			return
		}
	}
	if in.DueDate != "" {
		due, err := time.Parse(time.DateOnly, in.DueDate)
		if err != nil || due.Year() == 0 || in.Reverses != "" || (in.Kind != "borrow" && in.Kind != "lend") {
			writeError(w, 400, "Tanggal jatuh tempo hanya untuk pinjaman baru. Gunakan tanggal yang valid.")
			return
		}
	}
	in.Party = strings.Join(strings.Fields(in.Party), " ")
	if strings.EqualFold(in.Party, "Tanpa nama (saldo lama)") {
		writeError(w, 400, "Nama ini khusus untuk saldo lama. Gunakan nama lain.")
		return
	}
	if utf8.RuneCountInString(in.Party) > 100 || strings.ContainsRune(in.Party, 0) || (in.Party != "" && (in.Kind == "capital" || in.Kind == "expense")) {
		writeError(w, 400, "Periksa nama pihak (maksimal 100 karakter).")
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.Reverses = strings.ToLower(in.Reverses)
	amount, err := strconv.ParseInt(in.Amount, 10, 64)
	if in.Reason == "" || utf8.RuneCountInString(in.Reason) > 300 || strings.ContainsRune(in.Reason, 0) ||
		(in.Reverses == "" && (err != nil || amount <= 0 || strconv.FormatInt(amount, 10) != in.Amount)) ||
		(in.Reverses != "" && (!isValidUUID(in.Reverses) || in.Amount != "")) {
		writeError(w, 400, "Isi keterangan dan nominal rupiah bulat positif atau pilih catatan yang perlu dikoreksi.")
		return
	}
	tx, ws, actor := s.expenseTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var id, priorAmount, priorReason, priorTarget, priorKind, priorApproval, priorParty, priorDue, priorCategory string
	err = tx.QueryRow(`SELECT id,coalesce(amount_minor::text,''),reason,coalesce(reverses_id::text,''),kind,coalesce(approved_balance::text,''),party,coalesce(to_char(due_date,'YYYY-MM-DD'),''),category FROM finance_expenses
 WHERE workspace_id=$1 AND request_key=$2`, ws, key).Scan(&id, &priorAmount, &priorReason, &priorTarget, &priorKind, &priorApproval, &priorParty, &priorDue, &priorCategory)
	status := 200
	if err == nil {
		if priorCategory != in.Category || priorDue != in.DueDate || priorParty != in.Party || priorAmount != in.Amount || priorReason != in.Reason || priorTarget != in.Reverses || priorKind != in.Kind || priorApproval != in.ApprovedBalance {
			writeError(w, 409, "Permintaan ini sudah digunakan untuk catatan lain.")
			return
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		// Old unnamed loans remain replayable, correctable and payable.
		if in.Party == "" && in.Reverses == "" && (in.Kind == "borrow" || in.Kind == "lend") {
			writeError(w, 400, "Isi nama pemberi atau penerima pinjaman.")
			return
		}
		// The workspace lock serializes the check and insert with payments and other expenses.
		var projected string
		var valid bool
		err = tx.QueryRow(cashBalances+`
		SELECT (cash + sign*value*CASE WHEN $2 IN ('expense','repay','lend') THEN -1 ELSE 1 END)::text,
		coalesce(p.debt,0) + sign*value*CASE $2 WHEN 'borrow' THEN 1 WHEN 'repay' THEN -1 ELSE 0 END >=0
		AND coalesce(p.receivable,0) + sign*value*CASE $2 WHEN 'lend' THEN 1 WHEN 'collect' THEN -1 ELSE 0 END >=0
		FROM balances LEFT JOIN parties p ON p.party=$5 CROSS JOIN (
		  SELECT 1 AS sign,$3::numeric AS value WHERE $4=''
		  UNION ALL SELECT -1,amount_minor FROM finance_expenses
		  WHERE workspace_id=$1 AND id=nullif($4,'')::uuid AND kind=$2 AND party=$5 AND reverses_id IS NULL
		  AND NOT EXISTS(SELECT FROM finance_expenses WHERE workspace_id=$1 AND reverses_id=nullif($4,'')::uuid)
		) movement`, ws, in.Kind, strconv.FormatInt(amount, 10), in.Reverses, in.Party).Scan(&projected, &valid)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !valid {
			writeError(w, 409, "Periksa catatan asal dan sisa utang atau piutang.")
			return
		}
		if err != nil {
			writeError(w, 500, "Saldo tidak dapat diperiksa.")
			return
		}
		outgoing := in.Kind == "expense" || in.Kind == "repay" || in.Kind == "lend"
		if outgoing == (in.Reverses == "") && strings.HasPrefix(projected, "-") {
			if in.ApprovedBalance != projected {
				writeError(w, 409, "Kas akan defisit. Muat ulang laporan dan setujui saldo terbaru.")
				return
			}
		} else if in.ApprovedBalance != "" {
			writeError(w, 409, "Saldo berubah. Muat ulang laporan.")
			return
		}
		status = 201
		action := "expense_recorded"
		if in.Reverses != "" {
			action = "expense_reversed"
		}
		if in.Kind != "expense" {
			action = "financing_recorded"
			if in.Reverses != "" {
				action = "financing_reversed"
			}
		}
		err = tx.QueryRow(`INSERT INTO finance_expenses(workspace_id,request_key,recorded_by,reason,amount_minor,reverses_id,kind,approved_balance,party,due_date,category)
 SELECT $1,$2,$3,$4,nullif($5,'')::bigint,nullif($6,'')::uuid,$7,nullif($8,'')::numeric,$9,nullif($10,'')::date,$11
 WHERE $6='' OR EXISTS(SELECT FROM finance_expenses WHERE workspace_id=$1 AND id=nullif($6,'')::uuid AND reverses_id IS NULL)
 ON CONFLICT DO NOTHING RETURNING id`, ws, key, actor, in.Reason, in.Amount, in.Reverses, in.Kind, in.ApprovedBalance, in.Party, in.DueDate, in.Category).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 409, "Pengeluaran tidak ditemukan atau sudah dikoreksi.")
			return
		}
		if err == nil {
			err = writeBusinessAudit(tx, ws, actor, action, "finance_expense", id, `{"currency":"IDR"}`)
		}
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Pengeluaran belum dapat disimpan.")
		return
	}
	writeJSON(w, status, map[string]string{"id": id})
}

func financePeriod(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	q := r.URL.Query()
	month := q.Get("month")
	page, err := strconv.Atoi(q.Get("page"))
	_, dateErr := time.Parse("2006-01", month)
	if err != nil || dateErr != nil || month[:4] == "0000" || page < 1 || page > 1000000 || r.URL.RawQuery != "month="+month+"&page="+strconv.Itoa(page) {
		writeError(w, 400, "Pilih bulan dan halaman yang valid.")
		return "", 0, false
	}
	return month, page, true
}

// Apply corrections in their posting month. Earlier reports keep their original amounts.
func (s *server) handleFinanceResults(w http.ResponseWriter, r *http.Request) {
	month, page, ok := financePeriod(w, r)
	if !ok {
		return
	}
	tx, ws, _ := s.expenseTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	result, err := readMonthlyResult(tx, ws, month, page)
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Laporan belum dapat dimuat.")
		return
	}
	writeJSON(w, 200, result)
}

// Tracked operating funds exclude customer deposits and change. Financing changes
// current funds and principal balances independently of the monthly result.
const cashBalances = `WITH active_entries AS (
 SELECT e.id,e.recorded_at,e.due_date,e.party,e.kind,e.amount_minor FROM finance_expenses e WHERE e.workspace_id=$1 AND e.reverses_id IS NULL
 AND NOT EXISTS (SELECT FROM finance_expenses x WHERE x.workspace_id=e.workspace_id AND x.reverses_id=e.id)
), parties AS (
 SELECT party,
 sum(CASE kind WHEN 'borrow' THEN amount_minor WHEN 'repay' THEN -amount_minor ELSE 0 END) debt,
 sum(CASE kind WHEN 'lend' THEN amount_minor WHEN 'collect' THEN -amount_minor ELSE 0 END) receivable
 FROM active_entries WHERE kind NOT IN ('capital','expense') GROUP BY party
), balances AS (
 SELECT coalesce((SELECT sum(p.amount_minor) FROM rental_payments p WHERE p.workspace_id=$1 AND p.currency='IDR'
 AND NOT EXISTS(SELECT FROM rental_payment_reversals r WHERE r.workspace_id=p.workspace_id AND r.payment_id=p.id)),0)
 - coalesce((SELECT sum(c.deposit_minor) FROM rental_bill_credits c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
 WHERE c.workspace_id=$1 AND f.currency='IDR'),0)
 + coalesce(sum(CASE WHEN kind IN ('expense','repay','lend') THEN -amount_minor ELSE amount_minor END),0) cash,
 coalesce(sum(CASE kind WHEN 'borrow' THEN amount_minor WHEN 'repay' THEN -amount_minor ELSE 0 END),0) debt,
 coalesce(sum(CASE kind WHEN 'lend' THEN amount_minor WHEN 'collect' THEN -amount_minor ELSE 0 END),0) receivable
 FROM active_entries
)`

const financeReportSQL = cashBalances + `, bounds AS (
 SELECT $2::date::timestamp AT TIME ZONE 'Asia/Jakarta' AS lo,
 ($2::date + interval '1 month') AT TIME ZONE 'Asia/Jakarta' AS hi
 ), receipts AS (
 SELECT p.approved_at AS at_time,p.amount_minor AS amount FROM rental_payments p,bounds
 WHERE p.workspace_id=$1 AND p.currency='IDR' AND p.approved_at<hi
 UNION ALL
 SELECT r.approved_at,-p.amount_minor FROM rental_payment_reversals r JOIN rental_payments p ON p.workspace_id=r.workspace_id AND p.id=r.payment_id,bounds
 WHERE r.workspace_id=$1 AND p.currency='IDR' AND r.approved_at<hi
 UNION ALL
 SELECT c.recorded_at,-c.deposit_minor FROM rental_bill_credits c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id),bounds
 WHERE c.workspace_id=$1 AND f.currency='IDR' AND c.recorded_at<hi AND c.deposit_minor>0
 ), costs AS (
 SELECT e.id,coalesce(original.category,e.category) category,e.due_date,e.party,e.kind,e.reason,e.recorded_at,e.reverses_id,original.recorded_at AS original_at,original.reason AS original_reason,coalesce(e.amount_minor,-original.amount_minor) AS amount
 FROM finance_expenses e LEFT JOIN finance_expenses original ON original.workspace_id=e.workspace_id AND original.id=e.reverses_id,bounds
 WHERE e.workspace_id=$1 AND e.recorded_at<hi
 ), movements AS (
 SELECT at_time,amount FROM receipts UNION ALL
 SELECT recorded_at,CASE WHEN kind IN ('expense','repay','lend') THEN -amount ELSE amount END FROM costs
 ), flows AS (
 SELECT coalesce(sum(amount) FILTER (WHERE at_time<lo),0) opening,
 coalesce(sum(amount) FILTER (WHERE at_time>=lo AND amount>0),0) incoming,
 coalesce(-sum(amount) FILTER (WHERE at_time>=lo AND amount<0),0) outgoing
 FROM movements,bounds
 ), operating AS (
 SELECT at_time,amount AS received,0::bigint AS spent FROM receipts
 UNION ALL
 SELECT recorded_at,0,amount FROM costs WHERE kind='expense'
 ), by_month AS (
 SELECT date_trunc('month',at_time AT TIME ZONE 'Asia/Jakarta') AS period,
 sum(received) AS received,sum(spent) AS spent
 FROM operating WHERE at_time >= (date_trunc('year',$2::timestamp)-interval '1 year') AT TIME ZONE 'Asia/Jakarta'
 GROUP BY 1
 ), annual AS (
 SELECT to_char(m,'YYYY-MM') AS month,coalesce(cur.received,0)::text AS income_minor,
 coalesce(cur.spent,0)::text AS expense_minor,coalesce(prev.received,0)::text AS previous_income_minor,
 coalesce(prev.spent,0)::text AS previous_expense_minor
 FROM generate_series(date_trunc('year',$2::timestamp),$2::timestamp,interval '1 month') AS m
 LEFT JOIN by_month cur ON cur.period=m
 LEFT JOIN by_month prev ON prev.period=m-interval '1 year'
 ), monthly AS (
 SELECT date_trunc('month',at_time AT TIME ZONE 'Asia/Jakarta') AS period,sum(amount) AS net
 FROM movements WHERE at_time >= ($2::date - interval '5 months') AT TIME ZONE 'Asia/Jakarta'
 GROUP BY 1
 ), trend AS (
 SELECT to_char(m,'YYYY-MM') AS month,coalesce(net,0)::text AS change_minor
 FROM generate_series($2::date - interval '5 months',$2::timestamp,interval '1 month') m
 LEFT JOIN monthly ON period=m WHERE m>=timestamp '0001-01-01'
 ), loans AS (
 -- Remaining principal occupies the most recent loans first (oldest paid first).
 SELECT e.id,e.party,e.kind,e.due_date,e.recorded_at,
 least(e.amount_minor,(CASE e.kind WHEN 'borrow' THEN p.debt ELSE p.receivable END) -
 coalesce(sum(e.amount_minor) OVER (PARTITION BY e.party,e.kind ORDER BY e.recorded_at DESC,e.id DESC
 ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING),0)) AS remaining
 FROM active_entries e JOIN parties p USING(party) WHERE e.kind IN ('borrow','lend')
 ), schedule AS (
 SELECT id,party,kind,due_date,recorded_at,remaining::text AS remaining_minor,
 due_date-(now() AT TIME ZONE 'Asia/Jakarta')::date AS days_left
 FROM loans WHERE remaining>0 AND due_date IS NOT NULL
 ), category_totals AS (
 SELECT coalesce(nullif(category,''),'uncategorized') AS code,sum(amount)::text AS spent_minor
 FROM costs,bounds WHERE kind='expense' AND recorded_at>=lo GROUP BY 1
 ), budget AS (
 SELECT revision,amount_minor FROM finance_budgets WHERE workspace_id=$1 AND period=$2::date ORDER BY revision DESC LIMIT 1
 ), totals AS (
 SELECT coalesce((SELECT sum(amount) FROM receipts,bounds WHERE at_time>=lo),0) income,coalesce(sum(amount) FILTER (WHERE kind='expense'),0) expense,count(*) entries FROM costs,bounds WHERE recorded_at>=lo
 )`

func readMonthlyResult(tx *sql.Tx, ws, month string, page int) (json.RawMessage, error) {
	var result json.RawMessage
	// Value each affected component from its handover revision. A set can have
	// both damage and loss, even before the parent rental is fully returned.
	err := tx.QueryRow(financeReportSQL+`, incident_items AS (
 SELECT r.outcome,(item->>'asset_cost_idr')::numeric cost
 FROM rental_component_receipts r
 JOIN rental_custody_sets s USING(workspace_id,rental_contract_id)
 JOIN asset_component_rosters a ON a.workspace_id=s.workspace_id AND a.asset_id=s.asset_id AND a.revision=s.roster_revision
 CROSS JOIN bounds CROSS JOIN LATERAL jsonb_array_elements(a.items) item
 WHERE r.workspace_id=$1 AND r.resolved_at>=lo AND r.resolved_at<hi
 AND r.outcome IN ('damaged','lost') AND item->>'code'=ANY(r.item_codes)
 UNION ALL
 SELECT c.status,NULL::numeric FROM rental_custody c CROSS JOIN bounds
 WHERE c.workspace_id=$1 AND c.resolved_at>=lo AND c.resolved_at<hi AND c.status IN ('damaged','lost')
 AND NOT EXISTS (SELECT FROM rental_custody_sets s WHERE s.workspace_id=c.workspace_id AND s.rental_contract_id=c.rental_contract_id)
 ), detail AS (
 SELECT c.id,c.category,c.due_date,c.party,c.kind,c.reason,c.original_at,c.original_reason,c.recorded_at,c.reverses_id,c.amount::text amount_minor,
 EXISTS(SELECT FROM finance_expenses x WHERE x.workspace_id=$1 AND x.reverses_id=c.id) reversed
 FROM costs c,bounds WHERE c.recorded_at>=lo ORDER BY c.recorded_at DESC,c.id DESC LIMIT 20 OFFSET $3
 )
 SELECT json_build_object('reported_at',now(),'opening_minor',opening::text,'incoming_minor',incoming::text,'outgoing_minor',outgoing::text,
 'incidents',CASE WHEN app.can_manage_rental_settings($1) THEN
 (SELECT json_build_object('damaged',count(*) FILTER(WHERE outcome='damaged'),
 'lost',count(*) FILTER(WHERE outcome='lost'),
 'unknown',count(*) FILTER(WHERE cost IS NULL OR cost=0),
 'damaged_cost_minor',coalesce(sum(cost) FILTER(WHERE outcome='damaged'),0)::text,
 'lost_cost_minor',coalesce(sum(cost) FILTER(WHERE outcome='lost'),0)::text,
 'damage_billed_minor',(SELECT coalesce(sum(d.amount_minor),0)::text FROM rental_damage_assessments d,bounds
 WHERE d.workspace_id=$1 AND d.assessed_at>=lo AND d.assessed_at<hi))
 FROM incident_items) END,
 'budget_revision',coalesce((SELECT revision FROM budget),0),
 'budget_minor',coalesce((SELECT amount_minor FROM budget),0)::text,
 'available_minor',(SELECT (amount_minor-expense)::text FROM budget WHERE amount_minor>0),
 'categories',coalesce((SELECT json_agg(category_totals ORDER BY spent_minor::numeric DESC,code) FROM category_totals),'[]'),
 'annual',(SELECT json_agg(annual ORDER BY month) FROM annual),
 'trend',(SELECT json_agg(trend ORDER BY month) FROM trend),
 'schedule',coalesce((SELECT json_agg(schedule ORDER BY due_date,recorded_at,id) FROM schedule),'[]'),
 'closing_minor',(opening+incoming-outgoing)::text,
 'parties',coalesce((SELECT json_agg(json_build_object('party',party,'debt_minor',debt::text,'receivable_minor',receivable::text) ORDER BY party)
 FROM parties WHERE debt<>0 OR receivable<>0),'[]'),
 'income_minor',income::text,'expense_minor',expense::text,'net_minor',(income-expense)::text,
 'cash_minor',cash::text,'debt_minor',debt::text,'receivable_minor',receivable::text,'entries',entries,'records',coalesce((SELECT json_agg(detail ORDER BY recorded_at DESC,id DESC) FROM detail),'[]')) FROM totals CROSS JOIN balances CROSS JOIN flows`, ws, month+"-01", (page-1)*20).Scan(&result)
	return result, err
}
