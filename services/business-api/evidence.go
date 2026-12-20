package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

type evidenceStore struct {
	endpoint    string
	credentials aws.Credentials
}

func configuredEvidenceStore() (evidenceStore, bool) {
	st := evidenceStore{strings.TrimSuffix(os.Getenv("UMNIA_EVIDENCE_ENDPOINT"), "/"), aws.Credentials{AccessKeyID: os.Getenv("UMNIA_EVIDENCE_KEY"), SecretAccessKey: os.Getenv("UMNIA_EVIDENCE_SECRET")}}
	u, err := url.Parse(st.endpoint)
	return st, err == nil && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery && (u.Scheme == "https" || st.endpoint == "http://rustfs:9000" || st.endpoint == "http://127.0.0.1:9000") && st.credentials.HasKeys()
}

var evidenceHTTP = &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func evidenceHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (st evidenceStore) request(ctx context.Context, method, ws, id string, data []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, st.endpoint+"/umnia-evidence/"+ws+"/"+id, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	hash := evidenceHash(data)
	req.Header.Set("X-Amz-Content-Sha256", hash)
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "image/png")
		req.Header.Set("If-None-Match", "*")
	}
	if err = v4.NewSigner().SignHTTP(ctx, st.credentials, req, hash, "s3", "us-east-1", time.Now().UTC()); err != nil {
		return 0, nil, err
	}
	resp, err := evidenceHTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (128<<10)+1))
	return resp.StatusCode, raw, err
}

// Never replace a mismatched object. A missing copy may be republished
// from the immutable recovery row only on an explicit authenticated write.
func (st evidenceStore) verify(ctx context.Context, ws, id, digest string, local []byte, publish bool) string {
	if !isValidUUID(ws) || !isValidUUID(id) || evidenceHash(local) != digest {
		return "mismatch"
	}
	if publish {
		status, _, err := st.request(ctx, http.MethodPut, ws, id, local)
		if err != nil || (status != 200 && status != 412) {
			return "offline"
		}
	}
	status, raw, err := st.request(ctx, http.MethodGet, ws, id, nil)
	if err != nil {
		return "offline"
	}
	if status == 404 {
		return "missing"
	}
	if status != 200 {
		return "offline"
	}
	if evidenceHash(raw) != digest {
		return "mismatch"
	}
	return "verified"
}

func (s *server) correctionEvidence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	proposal := strings.ToLower(r.PathValue("proposal_id"))
	if !isValidUUID(proposal) || r.URL.RawQuery != "" {
		writeError(w, 400, "Usulan tidak valid.")
		return
	}
	post := r.Method == http.MethodPost
	var input struct {
		PNG     string `json:"png"`
		Publish bool   `json:"publish"`
	}
	if post {
		if decodeBoundedJSON(w, r, &input, 180<<10) != nil || (input.PNG != "") == input.Publish {
			writeError(w, 400, "Pilih satu bukti atau kirim ulang salinan tersimpan.")
			return
		}
	}
	tx, ws, actor := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	if post && !input.Publish {
		png, ok := profilePNG(input.PNG)
		if !ok {
			writeError(w, 400, "Gunakan PNG maksimal 512 × 512 piksel dan 128 KB.")
			return
		}
		input.PNG = png
	}
	fail := func() { writeError(w, 503, "Bukti belum dapat diperiksa. Muat ulang sebelum mencoba lagi.") }
	if post {
		if err := lockWorkspace(tx, ws); err != nil {
			fail()
			return
		}
	}
	var allowed, author, closed bool
	err := tx.QueryRowContext(r.Context(), `SELECT app.component_permission($1,'manage_business_data') AND (p.proposed_by=$3 OR app.is_workspace_owner($1)),p.proposed_by=$3,
 EXISTS(SELECT FROM rental_payment_reversals v WHERE v.workspace_id=p.workspace_id AND v.payment_id=p.payment_id)
 FROM rental_payment_reversal_proposals p WHERE p.workspace_id=$1 AND p.id=$2`, ws, proposal, actor).Scan(&allowed, &author, &closed)
	if err == sql.ErrNoRows || err == nil && !allowed {
		writeError(w, 403, "Bukti ini tidak dapat diakses.")
		return
	}
	if err != nil {
		fail()
		return
	}
	if msg, err := financeGuard(tx, ws); err != nil {
		fail()
		return
	} else if msg != "" {
		writeError(w, 403, "Keuangan perlu aktif untuk membuka bukti.")
		return
	}
	var id, digest, encoded string
	err = tx.QueryRowContext(r.Context(), "SELECT object_id,sha256,recovery_png FROM correction_evidence WHERE workspace_id=$1 AND proposal_id=$2", ws, proposal).Scan(&id, &digest, &encoded)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		fail()
		return
	}
	store, configured := configuredEvidenceStore()
	status := 200
	if id == "" {
		if !post {
			writeJSON(w, 200, map[string]any{"state": "empty", "can_upload": author && !closed && configured, "unavailable": author && !closed && !configured})
			return
		}
		if !configured {
			writeError(w, 503, "Penyimpanan bukti belum dihubungkan.")
			return
		}
		if input.Publish || closed || !author {
			writeError(w, 409, "Hanya pengusul dapat menambahkan bukti sebelum persetujuan.")
			return
		}
		encoded = input.PNG
		data, _ := base64.StdEncoding.DecodeString(encoded)
		digest = evidenceHash(data)
		err = tx.QueryRowContext(r.Context(), `INSERT INTO correction_evidence(workspace_id,proposal_id,recorded_by,recovery_png,sha256)
   VALUES($1,$2,$3,$4,$5) RETURNING object_id`, ws, proposal, actor, encoded, digest).Scan(&id)
		if err != nil || writeBusinessAudit(tx, ws, actor, "correction_evidence_added", "reversal_proposal", proposal, "{}") != nil {
			fail()
			return
		}
		status = 201
	} else if post && !input.Publish && (!author || encoded != input.PNG) {
		writeError(w, 409, "Bukti sudah tersimpan dan tidak dapat diganti.")
		return
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > 128<<10 || evidenceHash(data) != digest {
		fail()
		return
	}
	if post && status != 201 && writeBusinessAudit(tx, ws, actor, "correction_evidence_publish_requested", "reversal_proposal", proposal, "{}") != nil {
		fail()
		return
	}
	if err = tx.Commit(); err != nil {
		fail()
		return
	}
	state := "offline"
	if configured {
		state = store.verify(r.Context(), ws, id, digest, data, post)
	}
	writeJSON(w, status, map[string]any{"state": state, "png": encoded, "sha256": digest})
}
