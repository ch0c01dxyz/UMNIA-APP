package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type sandboxCase struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

var sandboxCases = []sandboxCase{
	{"camera", "Kamera akan diserahkan", "Dalam contoh ini, kamera sudah menyala. Pelanggan akan membawanya bersama baterai cadangan dan tas."},
	{"tent", "Tenda baru dikembalikan", "Dalam contoh ini, tenda kembali dalam keadaan basah. Satu kantong berisi tiang dan pasak belum diperiksa."},
}

var sandboxChecks = map[string]string{
	"accessories":  "Cocokkan kelengkapan dengan daftar barang.",
	"condition":    "Periksa kondisi barang bersama pelanggan.",
	"packing":      "Periksa cara penyimpanan dan pengemasan barang.",
	"instructions": "Tunjukkan cara memakai dan merawat barang kepada pelanggan.",
}

const defaultSandboxModel = "bansosmontera/glm-5.3-flash"

type managedSandbox struct{ endpoint, key, model string }

func sandboxConfig(workspace string) (managedSandbox, bool) {
	config := managedSandbox{key: os.Getenv("UMNIA_AI_ROUTER_KEY"), model: os.Getenv("UMNIA_AI_MODEL")}
	if config.model == "" {
		config.model = defaultSandboxModel
	}
	// These are the two documented local akanesia-router listeners. The browser
	// cannot set a destination, model, credential or prompt.
	host, port := os.Getenv("UMNIA_AI_ROUTER_HOST"), os.Getenv("UMNIA_AI_ROUTER_PORT")
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "20127"
	}
	if (host != "127.0.0.1" && host != "host.docker.internal") || (port != "20127" && port != "20128") ||
		config.key == "" || !isValidUUID(workspace) || !strings.EqualFold(workspace, os.Getenv("UMNIA_AI_PILOT_WORKSPACE")) {
		return managedSandbox{}, false
	}
	config.endpoint = "http://" + host + ":" + port + "/v1/chat/completions"
	return config, true
}

// No system proxy or redirect can receive the router credential.
var sandboxHTTP = &http.Client{Transport: &http.Transport{}, Timeout: 55 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (cfg managedSandbox) suggest(ctx context.Context, scenario sandboxCase) ([]string, error) {
	prompt := "Prioritaskan dua pemeriksaan paling relevan untuk contoh persewaan ini. " +
		"Pilih dari accessories (kelengkapan), condition (kondisi), packing (penyimpanan), instructions (petunjuk penggunaan). " +
		"Jawab hanya dengan array JSON berisi dua kode yang berbeda. Contoh kasus: " + scenario.Description
	payload := map[string]any{"model": cfg.model, "stream": false, "max_tokens": 256,
		"messages": []map[string]string{{"role": "user", "content": prompt}}}
	if cfg.model == defaultSandboxModel {
		payload["thinking"] = map[string]string{"type": "disabled"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := sandboxHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("router unavailable")
	}
	const limit = 16 * 1024
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var result struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role         string            `json:"role"`
				Content      string            `json:"content"`
				ToolCalls    []json.RawMessage `json:"tool_calls"`
				FunctionCall *json.RawMessage  `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &result) != nil || len(result.Choices) != 1 {
		return nil, errors.New("invalid router response")
	}
	choice := result.Choices[0]
	var codes []string
	if choice.FinishReason != "stop" || choice.Message.Role != "assistant" || len(choice.Message.ToolCalls) != 0 || choice.Message.FunctionCall != nil ||
		json.Unmarshal([]byte(choice.Message.Content), &codes) != nil || len(codes) != 2 || codes[0] == codes[1] ||
		sandboxChecks[codes[0]] == "" || sandboxChecks[codes[1]] == "" {
		return nil, errors.New("invalid model selection")
	}
	// Render only our approved labels. Model text is never returned or executed.
	return []string{sandboxChecks[codes[0]], sandboxChecks[codes[1]]}, nil
}

func (s *server) handleAISandbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	id := r.PathValue("id")
	if !isValidUUID(id) || r.URL.RawQuery != "" || r.URL.ForceQuery || (r.Method == http.MethodGet && r.ContentLength != 0) {
		writeError(w, 400, "Tautan usaha tidak valid.")
		return
	}
	tx, err := beginTenant(s.db, subject, id)
	if err != nil {
		writeError(w, 500, "Akses usaha belum dapat diperiksa.")
		return
	}
	defer tx.Rollback()
	var owner string
	err = tx.QueryRowContext(r.Context(), `SELECT owner_subject_id FROM workspaces WHERE id=$1`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 403, "Anda tidak memiliki akses ke usaha ini.")
		return
	}
	if err != nil {
		writeError(w, 500, "Akses usaha belum dapat diperiksa.")
		return
	}
	cfg, configured := sandboxConfig(id)
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"configured": configured, "owner": owner == subject, "cases": sandboxCases})
		return
	}
	if owner != subject {
		writeError(w, 403, "Hanya pemilik usaha yang dapat menjalankan contoh AI.")
		return
	}
	var input struct {
		Case string `json:"case"`
	}
	if decodeStrictJSON(w, r, &input) != nil {
		writeError(w, 400, "Pilih salah satu contoh yang tersedia.")
		return
	}
	var scenario sandboxCase
	for _, c := range sandboxCases {
		if c.ID == input.Case {
			scenario = c
			break
		}
	}
	if scenario.ID == "" {
		writeError(w, 400, "Contoh tidak dikenal.")
		return
	}
	if !configured {
		writeError(w, 503, "Pengelola layanan belum mengaktifkan model AI untuk usaha ini.")
		return
	}
	// Reserve the attempt before egress, including timeouts. A second request
	// observes the committed reservation across browser tabs and API instances.
	if err = lockWorkspace(tx, id); err != nil {
		writeError(w, 500, "Batas penggunaan belum dapat diperiksa.")
		return
	}
	var used int
	err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND action='ai_sandbox_requested' AND created_at>now()-interval '24 hours'`, id).Scan(&used)
	if err != nil {
		writeError(w, 500, "Batas penggunaan belum dapat diperiksa.")
		return
	}
	if used >= 5 {
		writeError(w, 429, "Lima percobaan dalam 24 jam terakhir telah digunakan. Coba lagi nanti.")
		return
	}
	_, err = tx.ExecContext(r.Context(), `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,details)
      VALUES ($1,$2,'ai_sandbox_requested','synthetic_case',jsonb_build_object('case',$3::text,'model',$4::text))`, id, subject, scenario.ID, cfg.model)
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Percobaan belum dapat dicatat.")
		return
	}
	suggestions, err := cfg.suggest(r.Context(), scenario)
	if err != nil {
		writeError(w, 502, "Saran belum tersedia. Periksa koneksi model atau coba lagi nanti.")
		return
	}
	writeJSON(w, 200, map[string]any{"case": scenario.ID, "suggestions": suggestions})
}
