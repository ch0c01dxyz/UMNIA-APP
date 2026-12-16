package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const openAIEndpoint = "https://api.openai.com/v1/chat/completions"

var providerEndpoints = map[string]string{"openai": openAIEndpoint, "deepseek": "https://api.deepseek.com/chat/completions"}
var directModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$`)
var directKey = regexp.MustCompile(`^[A-Za-z0-9_-]{16,512}$`)

func byokCipher() cipher.AEAD {
	raw, err := base64.StdEncoding.DecodeString(os.Getenv("UMNIA_BYOK_MASTER_KEY"))
	if err != nil || len(raw) != 32 {
		return nil
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil
	}
	a, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil
	}
	return a
}

func binding(ws, provider, model string) []byte {
	return []byte("umnia/byok/v1/" + strings.ToLower(ws) + "/" + provider + "/" + model)
}

// Store only the service category, never the BYOK route revision.
func aiService(route string) string {
	if route == "" {
		return "managed"
	}
	provider, _, _ := strings.Cut(route, ":")
	return provider
}

// Only absence of a preference selects managed AI. Never reroute a failed BYOK call.
func workspaceAI(ctx context.Context, tx *sql.Tx, ws string) (managedSandbox, bool, string) {
	var provider, model string
	var sealed []byte
	err := tx.QueryRowContext(ctx, "SELECT provider,model,sealed_key FROM workspace_ai_settings WHERE workspace_id=$1", ws).Scan(&provider, &model, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		cfg, ok := sandboxConfig(ws)
		return cfg, ok, ""
	}
	a := byokCipher()
	if err != nil || a == nil || providerEndpoints[provider] == "" {
		return managedSandbox{}, false, ""
	}
	key, err := a.Open(nil, nil, sealed, binding(ws, provider, model))
	if err != nil {
		return managedSandbox{}, false, ""
	}
	revision := sha256.Sum256(sealed)
	return managedSandbox{endpoint: providerEndpoints[provider], key: string(key), model: model}, true, provider + ":" + base64.RawURLEncoding.EncodeToString(revision[:])
}

func (s *server) handleAISettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	ws := r.PathValue("id")
	if !isValidUUID(ws) || r.URL.RawQuery != "" || r.URL.ForceQuery || (r.Method == "GET" && r.ContentLength != 0) {
		writeError(w, 400, "Tautan pengaturan tidak valid.")
		return
	}
	ctx := r.Context()
	fail := func() { writeError(w, 500, "Pengaturan AI belum dapat diproses.") }
	tx, err := beginTenantSnapshot(ctx, s.db, subject, ws)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	var allowed bool
	if tx.QueryRowContext(ctx, "SELECT app.can_manage_ai($1)", ws).Scan(&allowed) != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, 403, "Hanya Pemilik dan Pengelola yang dapat mengatur AI.")
		return
	}
	a := byokCipher()
	if r.Method == "PUT" {
		var input struct {
			Mode     string `json:"mode"`
			Provider string `json:"provider"`
			Model    string `json:"model"`
			Key      string `json:"api_key"`
		}
		if decodeStrictJSON(w, r, &input) != nil {
			writeError(w, 400, "Isian pengaturan AI tidak valid.")
			return
		}
		switch input.Mode {
		case "managed":
			if input.Provider != "" || input.Model != "" || input.Key != "" {
				writeError(w, 400, "Pilih AI UMNIA tanpa kunci pribadi.")
				return
			}
			_, err = tx.ExecContext(ctx, "DELETE FROM workspace_ai_settings WHERE workspace_id=$1", ws)
		case "byok":
			if a == nil {
				writeError(w, 503, "Penyimpanan kunci AI belum tersedia.")
				return
			}
			if providerEndpoints[input.Provider] == "" || !directModel.MatchString(input.Model) || strings.HasPrefix(strings.ToLower(input.Model), "sk-") || !directKey.MatchString(input.Key) || strings.Contains(input.Model, input.Key) {
				writeError(w, 400, "Periksa penyedia, nama model, dan kunci API.")
				return
			}
			sealed := a.Seal(nil, nil, []byte(input.Key), binding(ws, input.Provider, input.Model))
			_, err = tx.ExecContext(ctx, `INSERT INTO workspace_ai_settings(workspace_id,provider,model,sealed_key)
 VALUES($1,$2,$3,$4) ON CONFLICT(workspace_id) DO UPDATE SET provider=excluded.provider,model=excluded.model,sealed_key=excluded.sealed_key`, ws, input.Provider, input.Model, sealed)
		default:
			writeError(w, 400, "Pilih layanan AI.")
			return
		}
		if err != nil {
			fail()
			return
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,details)
 VALUES($1,$2,'ai_settings_changed','workspace',jsonb_build_object('mode',$3::text,'provider',$4::text))`, ws, subject, input.Mode, input.Provider)
		if err != nil {
			fail()
			return
		}
	}
	mode := "byok"
	var provider, model string
	err = tx.QueryRowContext(ctx, "SELECT provider,model FROM workspace_ai_settings WHERE workspace_id=$1", ws).Scan(&provider, &model)
	if errors.Is(err, sql.ErrNoRows) {
		mode = "managed"
		if cfg, ok := sandboxConfig(ws); ok {
			model = cfg.model
		}
	} else if err != nil {
		fail()
		return
	}
	var usage json.RawMessage
	if r.Method == "GET" {
		if err := tx.QueryRowContext(ctx, monthlyAIUsage, ws).Scan(&usage); err != nil {
			fail()
			return
		}
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]any{"mode": mode, "provider": provider, "model": model, "byok_available": a != nil, "usage": usage})
}

// A missing report must never turn a completed inference into a retry.
// Keep the request as the source of truth for the period, mode and model.
func (s *server) tokenMeter(subject, ws, requestID string) func(int64, int64) {
	return func(input, output int64) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		tx, err := beginTenantSnapshot(ctx, s.db, subject, ws)
		if err != nil {
			return
		}
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,entity_id,details)
        VALUES($1,$2,'ai_tokens_reported','ai_request',$3,jsonb_build_object('input',$4::bigint,'output',$5::bigint))`, ws, subject, requestID, input, output)
		if err == nil {
			_ = tx.Commit()
		}
	}
}

const monthlyAIUsage = `
WITH period AS (
 SELECT date_trunc('month',now() AT TIME ZONE 'Asia/Jakarta') AS start
), events AS MATERIALIZED (
 SELECT id,entity_id,action,details FROM audit_events,period
 WHERE workspace_id=$1 AND action IN ('ai_chat_requested','ai_sandbox_requested','ai_tokens_reported')
 AND created_at BETWEEN (period.start AT TIME ZONE 'Asia/Jakarta') AND now()
), totals AS (
 SELECT coalesce(r.details->>'service','unknown') AS service, r.details->>'model' AS model,
 count(*) AS requests,count(t.id) AS reported,
 sum((t.details->>'input')::bigint) AS input_tokens,sum((t.details->>'output')::bigint) AS output_tokens
 FROM events r LEFT JOIN events t ON t.action='ai_tokens_reported' AND t.entity_id=r.id
 WHERE r.action IN ('ai_chat_requested','ai_sandbox_requested')
 GROUP BY 1,2
)
SELECT jsonb_build_object('start',period.start::date,'models',coalesce(
 (SELECT jsonb_agg(t ORDER BY requests DESC,service,model) FROM totals t),'[]')) FROM period`
