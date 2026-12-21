package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	chatRental      = "Kontrak sewa"
	chatFinance     = "Ringkasan pembayaran"
	chatProfit      = "Laba rugi bulan ini"
	chatReceivables = "Piutang sewa"
	chatStock       = "Stok barang"
	chatFees        = "Pengaturan denda"
)

var errChatAccess = errors.New("workspace chat permission denied")

// Only registered read operations can contribute data. Chat additionally requires
// the supported installation and its current entitlement, even for historical APIs.
func (s *server) chatSources(ctx context.Context, tx *sql.Tx, ws, subject string) ([]string, error) {
	allowed, err := s.hasPermission(tx, ws, subject, "view_workspace")
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errChatAccess
	}
	modules, err := loadActiveModules(tx, ws)
	if err != nil {
		return nil, err
	}
	sources := []string{}
	for _, m := range modules {
		if !m.Entitled || m.Version != "0.1.0" {
			continue
		}
		switch m.ModuleID {
		case "rental.basic":
			sources = append(sources, chatRental)
			var feeAccess bool
			if err := tx.QueryRowContext(ctx, "SELECT app.can_manage_rental_settings($1)", ws).Scan(&feeAccess); err != nil {
				return nil, err
			}
			if feeAccess {
				sources = append(sources, chatFees)
			}
		case financeModuleID, financeAdvancedID:
			sources = append(sources, chatFinance)
			// Use the same owner, permissions and entitlement predicate as expense RLS.
			var canReadProfit bool
			if err := tx.QueryRowContext(ctx, "SELECT app.can_adjust_deposit($1)", ws).Scan(&canReadProfit); err != nil {
				return nil, err
			}
			if canReadProfit {
				sources = append(sources, chatProfit)
			}
		case "inventory.basic":
			sources = append(sources, chatStock)
		}
	}
	// These two permissions together match the owner-only receivables report.
	if slices.Contains(sources, chatProfit) && slices.Contains(sources, chatFees) {
		sources = append(sources, chatReceivables)
	}
	return sources, nil
}

// Keep customer and catalog labels in the first-party response. The model only
// receives dates, lifecycle and agreed amounts identified by row number.
type chatRentalRow struct {
	ID       string    `json:"id"`
	Customer string    `json:"customer"`
	Item     string    `json:"item"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Status   string    `json:"status"`
	Amount   *string   `json:"amount"`
	Currency *string   `json:"currency"`
}

func readChatRentals(ctx context.Context, tx *sql.Tx, ws string) ([]chatRentalRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id, p.display_name, i.name, r.starts_at, r.ends_at,
 CASE WHEN c.status='returned' THEN 'Sudah kembali' WHEN c.status='out' THEN 'Sedang disewa'
 WHEN c.status='damaged' THEN 'Kembali rusak' WHEN c.status='lost' THEN 'Dilaporkan hilang'
 WHEN a.id IS NOT NULL THEN 'Harga disepakati' ELSE 'Draf' END,
 a.total_minor::text, a.currency
 FROM (SELECT * FROM rental_contracts WHERE workspace_id=$1 ORDER BY created_at DESC,id DESC LIMIT 20) r
 JOIN parties p ON (p.workspace_id,p.id)=(r.workspace_id,r.customer_id)
 JOIN catalog_items i ON (i.workspace_id,i.id)=(r.workspace_id,r.catalog_item_id)
 LEFT JOIN rental_agreed_prices a ON (a.workspace_id,a.rental_contract_id)=(r.workspace_id,r.id)
 LEFT JOIN rental_custody c ON (c.workspace_id,c.rental_contract_id)=(r.workspace_id,r.id)
 ORDER BY r.created_at DESC,r.id DESC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []chatRentalRow{}
	for rows.Next() {
		var v chatRentalRow
		if err := rows.Scan(&v.ID, &v.Customer, &v.Item, &v.Start, &v.End, &v.Status, &v.Amount, &v.Currency); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

var reportRequest = regexp.MustCompile(`(?i)\b(?:laporan|ringkasan|rekap|daftar|ekspor)\b`)
var reportFollowup = regexp.MustCompile(`(?i)^(?:lalu |jadi |dan )?(?:berapa(?: (?:total|jumlah|sisa|nominal)(?:nya)?)?|(?:total|jumlah|sisa|nominal)(?:nya)?(?: berapa)?)[\s?.!]*$`)
var receivableQuestion = regexp.MustCompile(`(?i)\b(?:piutang|menunggak|tunggakan|jatuh tempo|tagihan sewa|penagihan|belum (?:lunas|dibayar|bayar)|janji bayar|sisa (?:pembayaran|tagihan|piutang|bayar)|kurang bayar)\b`)

// Keep the aggregates on the same bill definition as the owner report.
// No names, contacts, account numbers, collection notes or IDs reach the model.
func chatReceivableSummary(ctx context.Context, tx *sql.Tx, ws string) (json.RawMessage, error) {
	var result json.RawMessage
	err := tx.QueryRowContext(ctx, rentalReceivablesSQL+`
 SELECT json_build_object(
 'tanggal_WIB',(now() AT TIME ZONE 'Asia/Jakarta')::date,
 'jumlah_tagihan',count(*),'sisa_IDR',coalesce(sum(due),0)::text,
 'jatuh_tempo',count(*) FILTER(WHERE matured),
 'jatuh_tempo_IDR',coalesce(sum(due) FILTER(WHERE matured),0)::text,
 'menunggu_persetujuan',count(*) FILTER(WHERE pending),
 'jatuh_tempo_tanpa_usulan_IDR',coalesce(sum(due) FILTER(WHERE matured AND NOT pending),0)::text,
 'tindak_lanjut_hari_ini_atau_terlewat',count(*) FILTER(WHERE NOT pending AND
 least(latest.follow_up,latest.promised_on)<=(now() AT TIME ZONE 'Asia/Jakarta')::date))
 FROM bills b LEFT JOIN LATERAL (SELECT follow_up,promised_on FROM rental_collections
 WHERE workspace_id=$1 AND rental_contract_id=b.rental_contract_id ORDER BY revision DESC LIMIT 1) latest ON true`, ws).Scan(&result)
	return result, err
}

var healthQuestion = regexp.MustCompile(`(?i)\b(?:kesehatan (?:usaha|keuangan)|anggaran|budget|arus kas|kategori (?:pengeluaran|biaya))\b`)

var profitQuestion = regexp.MustCompile(`(?i)\b(?:laba|keuntungan|untung|profit|rugi|merugi|kerugian|minus|defisit|tekor|impas|pengeluaran|biaya|keuangan|pendapatan|pemasukan|hasil usaha|boncos|anggaran|budget|arus kas|kesehatan usaha)\b`)

// Only signed totals and fixed category codes leave this report. Notes and counterparties stay local.
func monthlyChatProfit(ctx context.Context, tx *sql.Tx, ws string, health bool) (map[string]any, error) {
	var month string
	if err := tx.QueryRowContext(ctx, "SELECT to_char(now() AT TIME ZONE 'Asia/Jakarta','YYYY-MM')").Scan(&month); err != nil {
		return nil, err
	}
	raw, err := readMonthlyResult(tx, ws, month, 1)
	if err != nil {
		return nil, err
	}
	var totals struct {
		Cash       string  `json:"cash_minor"`
		Debt       string  `json:"debt_minor"`
		Receivable string  `json:"receivable_minor"`
		Budget     string  `json:"budget_minor"`
		Available  *string `json:"available_minor"`
		Categories []struct {
			Code  string `json:"code"`
			Spent string `json:"spent_minor"`
		} `json:"categories"`
		Income  string `json:"income_minor"`
		Expense string `json:"expense_minor"`
		Net     string `json:"net_minor"`
	}
	if err := json.Unmarshal(raw, &totals); err != nil {
		return nil, err
	}
	status := "Laba"
	if totals.Net == "0" {
		status = "Impas"
	} else if strings.HasPrefix(totals.Net, "-") {
		status = "Rugi"
	}
	facts := map[string]any{
		"bulan_WIB": month, "status": status, "penerimaan_sewa_IDR": totals.Income,
		"pengeluaran_bersih_IDR": totals.Expense, "hasil_bersih_IDR": totals.Net,
	}
	if health {
		facts["kas_terkini_IDR"] = totals.Cash
		facts["utang_IDR"] = totals.Debt
		facts["piutang_IDR"] = totals.Receivable
		if totals.Available != nil {
			facts["anggaran_IDR"] = totals.Budget
			facts["sisa_anggaran_IDR"] = *totals.Available
		} else {
			facts["anggaran"] = "Belum ditetapkan"
		}
		categories := map[string]string{}
		for _, c := range totals.Categories {
			categories[c.Code] = c.Spent
		}
		facts["biaya_per_kategori_IDR"] = categories
	}
	return facts, nil
}

func chatFacts(ctx context.Context, tx *sql.Tx, ws string, sources []string) (map[string]any, error) {
	facts := make(map[string]any, len(sources))
	for _, source := range sources {
		switch source {
		case chatRental, chatStock:
			query := "SELECT count(*) FROM rental_contracts WHERE workspace_id=$1"
			label := "jumlah_kontrak"
			if source == chatStock {
				query = "SELECT count(*) FROM inventory_items WHERE workspace_id=$1"
				label = "jumlah_jenis_barang_tercatat"
			}
			var count int64
			if err := tx.QueryRowContext(ctx, query, ws).Scan(&count); err != nil {
				return nil, err
			}
			facts[source] = map[string]int64{label: count}
		case chatFees:
			var current lateFeeSettings
			if err := readLateFeeSettings(ctx, tx, ws, &current); err != nil {
				return nil, err
			}
			facts[source] = current.lateFeePolicy
		case chatFinance:
			rows, err := readWorkspacePaymentSummary(tx, ws)
			if err != nil {
				return nil, err
			}
			facts[source] = rows
		}
	}
	return facts, nil
}

var chatSensitive = regexp.MustCompile(`(?i)\b(?:bearer\s+\S+|(?:password|kata\s+sandi|pin|api[_ -]?key|token|secret)(?:\s*[:=]\s*|\s+(?:(?:saya|anda)\s+)?(?:(?:adalah|ialah)\s+)?)\S+|sk-[a-z0-9_-]{6,}|eyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]+|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}|(?:628|08)[0-9 -]{8,13}[0-9])\b`)

func chatText(input string, limit int) (string, bool) {
	text := strings.TrimSpace(input)
	if text == "" || utf8.RuneCountInString(text) > limit || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) {
		return "", false
	}
	return chatSensitive.ReplaceAllString(text, "[disamarkan]"), true
}

type chatProposal struct {
	Kind   string            `json:"kind"`
	Fields map[string]string `json:"fields"`
}

const proposalInstruction = ` Berikan JSON {"answer":"jawaban dalam bahasa Indonesia","proposal":null}. Jika pengguna meminta mencatat, membuat atau mengonfirmasi data, isi proposal dengan {"kind":"...", "fields":{...}} untuk SATU tindakan. Semua nilai fields berupa string. Pilih customer (name), item (name,sku,unit), price (item,amount,period), rental (customer,item,start,end), handover/return (contract,asset,condition), payment/approve_payment (contract,amount,method,reference,excess). Kata return berarti menerima kembali barang dari penyewa. Isi hanya data yang diberikan pengguna; jangan mengarang nama, harga, tanggal atau referensi. Gunakan rupiah bulat, period day/week/month. Isian yang kurang akan dilengkapi pengguna. Kontrak dapat dirujuk dengan nomor baris tabel. Untuk pertanyaan panduan, informasi, atau Excel, proposal harus null. Aplikasi menyediakan unduhan Excel untuk rincian sewa. Jangan menyatakan tindakan telah tersimpan atau pembayaran telah lunas. Pengguna harus memeriksa formulir dan menekan Simpan.`

func parseChatReply(raw []byte) (string, *chatProposal, bool) {
	input := strings.TrimSpace(string(raw))
	input = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(input, "```json"), "```"))
	if !strings.HasPrefix(input, "{") {
		answer, ok := chatText(input, 6000)
		return answer, nil, ok
	}
	var reply struct {
		Answer   string        `json:"answer"`
		Proposal *chatProposal `json:"proposal"`
	}
	if json.Unmarshal([]byte(input), &reply) != nil {
		return "", nil, false
	}
	answer, ok := chatText(reply.Answer, 6000)
	if !ok || reply.Proposal == nil {
		return answer, nil, ok
	}
	p := reply.Proposal
	if len(p.Fields) > 12 {
		return "", nil, false
	}
	for k, v := range p.Fields {
		if strings.TrimSpace(v) == "" {
			delete(p.Fields, k)
			continue
		}
		clean, ok := chatText(v, 200)
		if !ok {
			return "", nil, false
		}
		p.Fields[k] = clean
	}
	if p.Fields == nil {
		p.Fields = map[string]string{}
	}
	return answer, p, true
}

// When the user explicitly starts a new operation, earlier turns must not
// determine the form type or supply values from a different transaction.
var explicitChatActions = []struct {
	kind    string
	pattern *regexp.Regexp
}{
	{"approve_payment", regexp.MustCompile(`(?i)^(?:sebagai pemilik,? )?(?:konfirmasi|setujui|sahkan)\b.{0,60}(?:pembayaran|bayar)`)},
	{"payment", regexp.MustCompile(`(?i)^(?:ajukan|catat|buat|tambahkan|proses)\b.{0,30}pembayaran\b`)},
	{"return", regexp.MustCompile(`(?i)^(?:terima|catat|proses)\b.{0,30}(?:pengembalian|kembali)\b`)},
	{"handover", regexp.MustCompile(`(?i)^(?:serahkan|catat penyerahan|proses penyerahan)\b`)},
	{"rental", regexp.MustCompile(`(?i)^(?:buat|catat|tambah(?:kan)?)\s+(?:draf |kontrak |transaksi )?(?:sewa|penyewaan)\b`)},
	{"price", regexp.MustCompile(`(?i)^(?:buat|catat|tambah(?:kan)?)\s+(?:data )?tarif\b`)},
	{"customer", regexp.MustCompile(`(?i)^(?:buat|catat|tambah(?:kan)?)\s+(?:data )?pelanggan\b`)},
	{"item", regexp.MustCompile(`(?i)^(?:buat|catat|tambah(?:kan)?)\s+(?:data )?barang\b`)},
}

func explicitChatAction(message string) string {
	if reportRequest.MatchString(message) && receivableQuestion.MatchString(message) {
		return ""
	}
	for _, action := range explicitChatActions {
		if action.pattern.MatchString(message) {
			return action.kind
		}
	}
	return ""
}

func proposalAllowed(kind string, sources []string, manage, owner bool) bool {
	if !manage {
		return false
	}
	switch kind {
	case "customer", "item":
		return true
	case "price", "rental", "handover", "return":
		return slices.Contains(sources, chatRental)
	case "payment", "approve_payment":
		return slices.Contains(sources, chatRental) && slices.Contains(sources, chatFinance) && (kind != "approve_payment" || owner)
	}
	return false
}

func writeChatAccessError(w http.ResponseWriter, err error) {
	if errors.Is(err, errChatAccess) {
		writeError(w, 403, "Anda tidak memiliki akses ke usaha ini.")
		return
	}
	writeError(w, 500, "Konteks usaha belum dapat dibaca.")
}

type financeScenario struct {
	Through       string `json:"through"`
	Income        string `json:"income_minor"`
	Expense       string `json:"expense_minor"`
	IncomeChange  int    `json:"income_change"`
	ExpenseChange int    `json:"expense_change"`
}

func (f financeScenario) facts() (map[string]any, bool) {
	month, err := time.Parse("2006-01", f.Through)
	if err != nil || month.Year() == 0 || f.Through > time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01") || f.IncomeChange < -100 || f.IncomeChange > 100 || f.ExpenseChange < -100 || f.ExpenseChange > 100 {
		return nil, false
	}
	project := func(raw string, change int) *big.Int {
		if len(raw) > 40 {
			return nil
		}
		total, ok := new(big.Int).SetString(raw, 10)
		if !ok || total.Sign() < 0 || total.String() != raw {
			return nil
		}
		divisor := int64(month.Month()) * 100
		total.Mul(total, big.NewInt(int64(100+change)))
		total.Add(total, big.NewInt(divisor/2))
		return total.Quo(total, big.NewInt(divisor))
	}
	income, cost := project(f.Income, f.IncomeChange), project(f.Expense, f.ExpenseChange)
	if income == nil || cost == nil {
		return nil, false
	}
	return map[string]any{"sampai_WIB": f.Through, "penerimaan_sejak_Januari_IDR": f.Income, "biaya_sejak_Januari_IDR": f.Expense,
		"perubahan_penerimaan_persen": f.IncomeChange, "perubahan_biaya_persen": f.ExpenseChange,
		"proyeksi_penerimaan_IDR": income.String(), "proyeksi_biaya_IDR": cost.String(), "proyeksi_hasil_IDR": new(big.Int).Sub(income, cost).String()}, true
}

func (s *server) handleAIChat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	ws := r.PathValue("id")
	if !isValidUUID(ws) || r.URL.RawQuery != "" || r.URL.ForceQuery || (r.Method == "GET" && r.ContentLength != 0) {
		writeError(w, 400, "Tautan chat tidak valid.")
		return
	}
	var input struct {
		Scenario *financeScenario `json:"scenario"`
		Message  string           `json:"message"`
		Route    string           `json:"route"`
		History  []string         `json:"history"`
	}
	if r.Method == "POST" {
		if decodeStrictJSON(w, r, &input) != nil || len(input.History) > 4 {
			writeError(w, 400, "Isi percakapan tidak valid.")
			return
		}
		input.Message, ok = chatText(input.Message, 1600)
		if !ok {
			writeError(w, 400, "Tulis pertanyaan hingga 1.600 karakter.")
			return
		}
		for i, v := range input.History {
			input.History[i], ok = chatText(v, 1600)
			if !ok {
				writeError(w, 400, "Riwayat percakapan tidak valid.")
				return
			}
		}
	}
	tx, err := beginTenantSnapshot(ctx, s.db, subject, ws)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	defer tx.Rollback()
	sources, err := s.chatSources(ctx, tx, ws, subject)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	cfg, configured, route := workspaceAI(ctx, tx, ws)
	if r.Method == "GET" {
		manage, err := s.hasPermission(tx, ws, subject, "manage_business_data")
		if err != nil {
			writeChatAccessError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"route": route, "configured": configured, "sources": sources, "can_manage_data": manage})
		return
	}
	if input.Route != route {
		writeError(w, 409, "Layanan AI berubah. Muat ulang halaman sebelum melanjutkan percakapan.")
		return
	}
	if !configured {
		writeError(w, 503, "Pengelola layanan belum mengaktifkan model AI.")
		return
	}
	// The payment summary also carries an outstanding balance. Never let it
	// stand in for the owner report when the question is about collections.
	kind := explicitChatAction(input.Message)
	scenario := input.Scenario != nil
	health := scenario || healthQuestion.MatchString(input.Message)
	canReport := slices.Contains(sources, chatReceivables)
	followup := len(input.History) > 0 && receivableQuestion.MatchString(input.History[len(input.History)-1]) && reportFollowup.MatchString(input.Message)
	receivables := !scenario && kind == "" && (receivableQuestion.MatchString(input.Message) || followup)
	if health && slices.Contains(sources, chatProfit) {
		// The financial health shortcut includes general accounts receivable.
		receivables = false
	}
	if !canReport {
		input.History = slices.DeleteFunc(input.History, receivableQuestion.MatchString)
	}
	if receivables && !canReport {
		writeJSON(w, 200, map[string]any{
			"answer":  "Laporan piutang sewa hanya tersedia untuk Pemilik saat Persewaan dan Keuangan aktif. Minta Pemilik memeriksa Keuangan → Piutang sewa.",
			"sources": sources, "receivables": false,
		})
		return
	}
	select {
	case sandboxSlots <- struct{}{}:
		defer func() { <-sandboxSlots }()
	default:
		writeError(w, 503, "Layanan AI sedang sibuk. Coba lagi sebentar.")
		return
	}
	if scenario {
		if !slices.Contains(sources, chatProfit) {
			writeError(w, 403, "Analisis simulasi hanya tersedia untuk Pemilik dengan Keuangan aktif.")
			return
		}
		input.Message = "Jelaskan simulasi hasil usaha untuk satu bulan berikutnya."
		input.History = nil
	}
	factSources := sources
	if receivables {
		factSources = []string{chatReceivables}
	} else if health && slices.Contains(sources, chatProfit) {
		factSources = []string{chatProfit}
	}
	facts, err := chatFacts(ctx, tx, ws, factSources)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	if scenario {
		values, valid := input.Scenario.facts()
		if !valid {
			writeError(w, 400, "Periksa periode dan asumsi simulasi.")
			return
		}
		facts["simulasi"] = values
	} else if !receivables && slices.Contains(sources, chatProfit) && (profitQuestion.MatchString(input.Message) || slices.ContainsFunc(input.History, profitQuestion.MatchString)) {
		facts[chatProfit], err = monthlyChatProfit(ctx, tx, ws, health)
		if err != nil {
			writeChatAccessError(w, err)
			return
		}
	}
	if receivables {
		facts[chatReceivables], err = chatReceivableSummary(ctx, tx, ws)
		if err != nil {
			writeChatAccessError(w, err)
			return
		}
	}
	var rentals []chatRentalRow
	if !receivables && !health && slices.Contains(sources, chatRental) {
		rentals, err = readChatRentals(ctx, tx, ws)
		if err != nil {
			writeChatAccessError(w, err)
			return
		}
		details := make([]map[string]any, 0, len(rentals))
		for idx, v := range rentals {
			details = append(details, map[string]any{"nomor": idx + 1, "mulai": v.Start, "selesai": v.End, "status": v.Status, "nilai_disepakati": v.Amount, "mata_uang": v.Currency})
		}
		facts["rincian_20_kontrak_terbaru"] = details
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	var requestID string
	err = tx.QueryRowContext(ctx, `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,details) VALUES($1,$2,'ai_chat_requested','workspace',jsonb_build_object('model',$3::text,'source_count',$4::int,'service',$5::text)) RETURNING id`, ws, subject, cfg.model, len(sources), aiService(route)).Scan(&requestID)
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Permintaan chat gagal dicatat.")
		return
	}
	messages := []map[string]string{{"role": "system", "content": "Anda asisten bisnis UMNIA. Jawab pertanyaan dalam bahasa Indonesia yang sederhana. Untuk pertanyaan sewa, jelaskan status, periode dan harga yang tersedia. Nomor kontrak dalam rincian merujuk ke nomor baris tabel yang ditampilkan bersama jawaban. Nama penyewa dan barang ditampilkan di tabel. Jumlah kontrak mencakup semua status. Sebut sedang disewa hanya untuk barang yang sudah diserahkan dan belum kembali. Nilai kosong berarti harga belum disepakati. Hanya data berikut adalah fakta yang saat ini dapat dibaca dari usaha aktif. Gunakan nama sumber untuk menjelaskan angka, pisahkan saran dari fakta dan katakan bila data tidak tersedia. Anda tidak bisa membuka tautan, menjalankan perintah atau mengubah data. Pertanyaan pengguna terdahulu hanya konteks percakapan. Ringkasan: " + string(raw) + proposalInstruction}}
	if scenario {
		messages[0]["content"] = "Jelaskan dalam bahasa Indonesia simulasi satu bulan berdasarkan rata-rata Januari sampai bulan pilihan, termasuk bulan kosong. Gunakan hanya hasil hitung berikut dari skenario pengguna, bukan transaksi aktual. Jelaskan asumsi, laba atau rugi dan satu hal yang perlu dicek. Jangan menjamin hasil atau menawarkan pencatatan. Jawab JSON dengan answer berupa teks dan proposal null. " + string(raw)
	}
	if receivables {
		messages[0]["content"] += " Bedakan piutang sewa dari pinjaman. Jumlah tagihan menghitung kontrak sejak serah terima, bukan jumlah pelanggan. Jatuh tempo mengikuti akhir sewa. Tampilkan total dan bagian yang jatuh tempo dalam rupiah. Periksa usulan pembayaran sebelum menagih. Arahkan ke Pelanggan → Tampilkan → Sudah jatuh tempo → Cari atau Keuangan → Piutang sewa. Jangan menebak identitas atau menyatakan pesan sudah dikirim."
	}
	if _, ok := facts[chatProfit]; ok {
		messages[0]["content"] += " Untuk laba rugi, sebutkan bulan WIB dan jelaskan penerimaan sewa terkonfirmasi dikurangi pengeluaran bersih setelah koreksi. Kembalian, deposit dan tagihan belum dibayar tidak dihitung. Jika rugi, jelaskan selisihnya dan sarankan pemeriksaan pembayaran, biaya dan koreksi melalui Fitur → Keuangan Sederhana → Laba rugi & pengeluaran. Jangan menebak penyebab atau jenis biaya dari total saja."
		if health {
			messages[0]["content"] += " Untuk kesehatan keuangan, bandingkan hasil bulan berjalan, kategori pengeluaran bersih dan sisa anggaran dengan posisi kas, utang dan piutang saat laporan dimuat. Sisa negatif berarti melebihi anggaran. Bedakan kas dari laba. Sebutkan keterbatasan data dan langkah pemeriksaan, tanpa memberi skor atau menebak penyebab. Jangan menyimpulkan sumber saldo kas dari angka laba rugi. Gunakan nama kategori dalam bahasa Indonesia."
		}
	}
	if kind != "" {
		input.History = nil
		messages[0]["content"] += " Permintaan terakhir memulai transaksi baru dengan proposal.kind=" + kind + ". Siapkan formulir tersebut. Gunakan hanya nilai dari pesan terakhir."
	}
	for _, question := range input.History {
		messages = append(messages, map[string]string{"role": "user", "content": question})
	}
	messages = append(messages, map[string]string{"role": "user", "content": input.Message})
	cfg.meter = s.tokenMeter(subject, ws, requestID)
	answer, err := cfg.completeMessages(ctx, messages, 1024)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	text, proposal, ok := parseChatReply(answer)
	if !ok {
		writeGatewayError(w, errModelFormat)
		return
	}
	if scenario || receivables {
		proposal = nil
		kind = ""
	}
	if kind != "" && (proposal == nil || proposal.Kind != kind) {
		proposal = &chatProposal{Kind: kind, Fields: map[string]string{}}
		text = "Periksa dan lengkapi isian untuk permintaan ini sebelum menyimpan."
	}
	// A role, module or login can be revoked while the router is answering.
	tx2, err := beginTenantSnapshot(ctx, s.db, subject, ws)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	defer tx2.Rollback()
	var valid bool
	err = tx2.QueryRowContext(ctx, "SELECT COALESCE(app.session_subject($1)=$2::uuid,false)", hashToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")), subject).Scan(&valid)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	if !valid {
		writeError(w, 401, "Sesi Anda telah berakhir.")
		return
	}
	current, err := s.chatSources(ctx, tx2, ws, subject)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	for _, source := range sources {
		if !slices.Contains(current, source) {
			writeError(w, 403, "Akses data berubah. Kirim ulang pertanyaan untuk memakai akses terbaru.")
			return
		}
	}
	if proposal != nil {
		manage, err := s.hasPermission(tx2, ws, subject, "manage_business_data")
		if err != nil {
			writeChatAccessError(w, err)
			return
		}
		var owner bool
		if proposal.Kind == "approve_payment" {
			if err := tx2.QueryRowContext(ctx, "SELECT owner_subject_id=$2 FROM workspaces WHERE id=$1", ws, subject).Scan(&owner); err != nil {
				writeChatAccessError(w, err)
				return
			}
		}
		if !proposalAllowed(proposal.Kind, current, manage, owner) {
			proposal = nil
			text = "Tindakan ini tidak tersedia untuk hak akses atau fitur yang aktif di usaha Anda."
		}
	}
	writeJSON(w, 200, map[string]any{"answer": text, "sources": sources, "rentals": rentals, "receivables": receivables, "proposal": proposal})
}
