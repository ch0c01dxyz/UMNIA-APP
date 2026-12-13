package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	chatRental  = "Kontrak sewa"
	chatFinance = "Ringkasan pembayaran"
	chatStock   = "Stok barang"
	chatFees    = "Pengaturan denda"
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
		case "finance.basic":
			sources = append(sources, chatFinance)
		case "inventory.basic":
			sources = append(sources, chatStock)
		}
	}
	return sources, nil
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

func writeChatAccessError(w http.ResponseWriter, err error) {
	if errors.Is(err, errChatAccess) {
		writeError(w, 403, "Anda tidak memiliki akses ke usaha ini.")
		return
	}
	writeError(w, 500, "Konteks usaha belum dapat dibaca.")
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
		Message string   `json:"message"`
		History []string `json:"history"`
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
	cfg, configured := sandboxConfig(ws)
	if r.Method == "GET" {
		writeJSON(w, 200, map[string]any{"configured": configured, "sources": sources})
		return
	}
	if !configured {
		writeError(w, 503, "Pengelola layanan belum mengaktifkan model AI.")
		return
	}
	select {
	case sandboxSlots <- struct{}{}:
		defer func() { <-sandboxSlots }()
	default:
		writeError(w, 503, "Layanan AI sedang sibuk. Coba lagi sebentar.")
		return
	}
	facts, err := chatFacts(ctx, tx, ws, sources)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		writeChatAccessError(w, err)
		return
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,details) VALUES($1,$2,'ai_chat_requested','workspace',jsonb_build_object('model',$3::text,'source_count',$4::int))`, ws, subject, cfg.model, len(sources))
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Permintaan chat gagal dicatat.")
		return
	}
	messages := []map[string]string{{"role": "system", "content": "Anda asisten bisnis UMNIA. Jawab pertanyaan dalam bahasa Indonesia yang sederhana dan ringkas. Hanya data ringkasan berikut adalah fakta yang saat ini dapat dibaca dari usaha aktif. Gunakan nama sumber untuk menjelaskan angka, pisahkan saran dari fakta dan katakan bila data tidak tersedia. Anda tidak bisa membuka tautan, menjalankan perintah atau mengubah data. Pertanyaan pengguna terdahulu hanya konteks percakapan. Ringkasan: " + string(raw)}}
	for _, question := range input.History {
		messages = append(messages, map[string]string{"role": "user", "content": question})
	}
	messages = append(messages, map[string]string{"role": "user", "content": input.Message})
	answer, err := cfg.completeMessages(ctx, messages, 1024)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	text, ok := chatText(string(answer), 6000)
	if !ok {
		writeGatewayError(w, errModelFormat)
		return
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
	writeJSON(w, 200, map[string]any{"answer": text, "sources": sources})
}
