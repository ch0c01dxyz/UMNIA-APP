package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"testing"
)

func TestDocumentProfile(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	cleanLateFeeFixture(t, env, ws, "rental_document_profiles")
	path := "/workspaces/" + ws + "/rental/document-profile"
	request := func(token string, body any, want int) map[string]any {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		status, p := doJSON(t, env.srv, method, path, token, body)
		if status != want {
			t.Fatal(status, p)
		}
		return p
	}
	request(owner, nil, 403)
	activateRental(t, env)
	p := request(owner, nil, 200)
	if p["revision"] != "" {
		t.Fatal(p)
	}
	for _, token := range []string{env.mgrToken, env.otherToken} {
		request(token, nil, 403)
		request(token, p, 403)
	}
	request(owner, map[string]string{"revision": ""}, 400)
	p["bank"] = "Bank QA"
	request(owner, p, 400)
	p["holder"] = "QA"
	p["account"] = "001234"
	p["whatsapp"] = "+62 812-3456789"
	p["signature"] = base64.StdEncoding.EncodeToString([]byte("<svg/>"))
	p["signer"] = "QA"
	request(owner, p, 400)
	var buf bytes.Buffer
	for _, width := range []int{513, 32} {
		buf.Reset()
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 32))); err != nil {
			t.Fatal(err)
		}
		p["signature"] = base64.StdEncoding.EncodeToString(buf.Bytes())
		if width > 512 {
			request(owner, p, 400)
		}
	}
	saved := request(owner, p, 200)
	request(owner, p, 409)
	current := request(owner, nil, 200)
	if current["account"] != "001234" || current["whatsapp"] != "+628123456789" || current["signature"] != saved["signature"] || current["revision"] != saved["revision"] {
		t.Fatal(current)
	}
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	call := archiveTestClient(t, env)
	snap := call(ws, "rental.basic", "export", owner, "", nil, 200)
	current["signature"] = ""
	current["account"] = "00005555"
	request(owner, current, 200)
	var report archiveReport
	if err := json.Unmarshal(call(ws, "rental.basic", "preview", owner, "", snap, 200), &report); err != nil || report.Conflicts != 1 || report.CanRestore {
		t.Fatal(err, report)
	}
}
