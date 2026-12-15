package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type backupEvent struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Result string    `json:"result"`
	Tag    string    `json:"tag"`
}

type backupReport struct {
	Next   *time.Time    `json:"next"`
	Events []backupEvent `json:"events"`
}

var archiveTag = regexp.MustCompile("^business-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}$")

func (report backupReport) valid() bool {
	if report.Events == nil || len(report.Events) > 20 {
		return false
	}
	for _, e := range report.Events {
		if e.At.IsZero() || (e.Action != "backup" && e.Action != "restore") {
			return false
		}
		if !archiveTag.MatchString(e.Tag) && !(e.Tag == "" && e.Action == "backup" && e.Result == "failed") {
			return false
		}
		switch e.Result {
		case "failed", "success":
		case "verified", "retention_failed":
			if e.Action != "backup" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func serveBackupHistory(w http.ResponseWriter, dir string) {
	w.Header().Set("Content-Type", "application/json")
	if dir == "" {
		io.WriteString(w, `{"configured":false}`)
		return
	}
	if !filepath.IsAbs(dir) {
		unavailable(w)
		return
	}
	path := filepath.Join(dir, "history.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if parent, statErr := os.Stat(dir); statErr == nil && parent.IsDir() {
			io.WriteString(w, `{"events":[]}`)
			return
		}
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		unavailable(w)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		unavailable(w)
		return
	}
	defer f.Close()
	var report backupReport
	data, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(data) > 16384 || json.Unmarshal(data, &report) != nil || !report.valid() {
		unavailable(w)
		return
	}
	// Only typed status fields may leave the host, never the original report.
	json.NewEncoder(w).Encode(report)
}
