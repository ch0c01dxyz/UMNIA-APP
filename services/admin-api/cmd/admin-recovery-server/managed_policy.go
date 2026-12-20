package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
)

const policyFile = "umnia-ai-policy.json"

var allowedModel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._/-]{0,159}|[A-Za-z0-9._/-]{0,154}:free)$`)

// Only publish the canonical, validated database fields. Never copy request bytes.
func policyBytes(raw json.RawMessage) []byte {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 3 {
		return nil
	}
	var model, url string
	if json.Unmarshal(fields["model"], &model) != nil || !allowedModel.MatchString(model) ||
		json.Unmarshal(fields["base_url"], &url) != nil || (url != "http://localhost:20127/v1" && url != "http://localhost:20128/v1") ||
		(string(fields["enabled"]) != "true" && string(fields["enabled"]) != "false") {
		return nil
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return nil
	}
	return data
}

func (s *signinService) policyStatus(raw json.RawMessage) string {
	if s.policyDir == "" {
		return "manual"
	}
	if !filepath.IsAbs(s.policyDir) {
		return "pending"
	}
	path := filepath.Join(s.policyDir, policyFile)
	info, err := os.Lstat(path)
	if len(raw) == 0 && os.IsNotExist(err) {
		return "unset"
	}
	expected := policyBytes(raw)
	if len(expected) == 0 || err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return "pending"
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(expected, policyBytes(actual)) {
		return "pending"
	}
	return "synced"
}

func (s *signinService) publishPolicy(ctx context.Context, store consoleStore, digest [32]byte) string {
	if s.policyDir == "" {
		return "manual"
	}
	if !filepath.IsAbs(s.policyDir) {
		return "pending"
	}
	raw, err := store.consoleRead(ctx, digest, false)
	var settings struct {
		Policy json.RawMessage `json:"ai_router"`
	}
	if err != nil || json.Unmarshal(raw, &settings) != nil {
		return "pending"
	}
	data := policyBytes(settings.Policy)
	if data == nil {
		return "pending"
	}
	// Dedicated service-owned directory. Readers mount the directory read-only.
	file, err := os.CreateTemp(s.policyDir, ".router-*")
	if err != nil {
		return "pending"
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err == nil {
		err = file.Chmod(0640)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil || ctx.Err() != nil {
		return "pending"
	}
	if os.Rename(file.Name(), filepath.Join(s.policyDir, policyFile)) != nil {
		return "pending"
	}
	return s.policyStatus(settings.Policy)
}
