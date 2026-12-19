package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var profilePhone = regexp.MustCompile(`^[+]?[0-9]{8,15}$`)
var profileAccount = regexp.MustCompile(`^[0-9]{4,34}$`)

func profilePNG(value string) (string, bool) {
	if value == "" {
		return "", true
	}
	const maxSize = 128 << 10
	if len(value) > base64.StdEncoding.EncodedLen(maxSize) {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(raw) > maxSize {
		return "", false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width > 512 || cfg.Height > 512 {
		return "", false
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", false
	}
	var clean bytes.Buffer
	if png.Encode(&clean, img) != nil || clean.Len() > maxSize {
		return "", false
	}
	return base64.StdEncoding.EncodeToString(clean.Bytes()), true
}

func readDocumentProfile(w http.ResponseWriter, r *http.Request) (map[string]string, string) {
	var input map[string]*string
	limits := map[string]int{"revision": 36, "address": 300, "whatsapp": 32, "bank": 80, "account": 34, "holder": 120, "note": 500, "signer": 100, "logo": 174764, "signature": 174764}
	if decodeBoundedJSON(w, r, &input, 384<<10) != nil || len(input) != len(limits) {
		return nil, "Periksa kelengkapan profil dan ukuran gambar."
	}
	p := make(map[string]string)
	for key, limit := range limits {
		if input[key] == nil {
			return nil, "Isian profil tidak lengkap."
		}
		v := strings.TrimSpace(strings.ReplaceAll(*input[key], "\r\n", "\n"))
		if utf8.RuneCountInString(v) > limit || strings.IndexFunc(v, func(c rune) bool { return unicode.IsControl(c) && !(c == '\n' && (key == "address" || key == "note")) }) >= 0 {
			return nil, "Periksa panjang dan karakter isian profil."
		}
		p[key] = v
	}
	p["whatsapp"] = strings.NewReplacer(" ", "", "-", "").Replace(p["whatsapp"])
	if p["whatsapp"] != "" && !profilePhone.MatchString(p["whatsapp"]) {
		return nil, "Masukkan nomor WhatsApp dengan 8 sampai 15 angka."
	}
	if p["bank"]+p["account"]+p["holder"] != "" && (p["bank"] == "" || !profileAccount.MatchString(p["account"]) || p["holder"] == "") {
		return nil, "Lengkapi bank, nomor rekening (4 sampai 34 angka), dan nama pemilik rekening."
	}
	if p["signature"] != "" && p["signer"] == "" {
		return nil, "Isi nama penanda tangan."
	}
	for _, k := range []string{"logo", "signature"} {
		img, ok := profilePNG(p[k])
		if !ok {
			return nil, "Gunakan gambar PNG maksimal 512 × 512 piksel dan 128 KB."
		}
		p[k] = img
	}
	return p, ""
}

func (s *server) handleDocumentProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.RawQuery != "" {
		writeError(w, 400, "Gunakan alamat profil tanpa parameter.")
		return
	}
	save := r.Method == http.MethodPost
	var p map[string]string
	if save {
		var msg string
		p, msg = readDocumentProfile(w, r)
		if msg != "" {
			writeError(w, 400, msg)
			return
		}
	}
	tx, ws, actor := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	ctx := r.Context()
	fail := func() { writeError(w, 500, "Profil dokumen belum dapat diproses. Coba lagi.") }
	if save && lockWorkspace(tx, ws) != nil {
		fail()
		return
	}
	var allowed bool
	if tx.QueryRowContext(ctx, "SELECT app.can_manage_rental_settings($1)", ws).Scan(&allowed) != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, 403, "Hanya Pemilik dengan Persewaan aktif yang dapat mengatur profil dokumen.")
		return
	}
	var revision string
	var current []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,to_jsonb(p)-'workspace_id' FROM rental_document_profiles p WHERE workspace_id=$1`, ws).Scan(&revision, &current)
	if err != nil && err != sql.ErrNoRows {
		fail()
		return
	}
	if !save {
		if current == nil {
			writeJSON(w, 200, map[string]string{"revision": "", "address": "", "whatsapp": "", "bank": "", "account": "", "holder": "", "note": "", "signer": "", "logo": "", "signature": ""})
			return
		}
		writeJSON(w, 200, json.RawMessage(current))
		return
	}
	if p["revision"] != revision {
		writeError(w, 409, "Profil telah berubah. Muat ulang halaman dan periksa data terbaru.")
		return
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO rental_document_profiles(workspace_id,address,whatsapp,bank,account,holder,note,signer,logo,signature)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT(workspace_id) DO UPDATE SET revision=gen_random_uuid(),address=excluded.address,whatsapp=excluded.whatsapp,
 bank=excluded.bank,account=excluded.account,holder=excluded.holder,note=excluded.note,signer=excluded.signer,logo=excluded.logo,signature=excluded.signature
 WHERE rental_document_profiles.revision::text=$11 RETURNING revision`, ws, p["address"], p["whatsapp"], p["bank"], p["account"], p["holder"], p["note"], p["signer"], p["logo"], p["signature"], revision).Scan(&revision)
	if err != nil || writeBusinessAudit(tx, ws, actor, "rental_document_profile_updated", "rental_document_profile", revision, "{}") != nil || tx.Commit() != nil {
		fail()
		return
	}
	p["revision"] = revision
	writeJSON(w, 200, p)
}
