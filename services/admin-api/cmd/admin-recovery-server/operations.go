package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type healthReport struct {
	At         time.Time `json:"at"`
	Web        *bool     `json:"web"`
	API        *bool     `json:"api"`
	BusinessDB *bool     `json:"business_db"`
	AdminDB    *bool     `json:"admin_db"`
	Router     *bool     `json:"router"`
	Model      string    `json:"model"`
	Available  *bool     `json:"model_available"`
	Enabled    *bool     `json:"ai_enabled"`
	Free       *int64    `json:"disk_free"`
	Total      int64     `json:"disk_total"`
}

func readReport(path string, limit int64, value any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return os.ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return os.ErrInvalid
	}
	return json.Unmarshal(data, value)
}

func serveHealth(w http.ResponseWriter, dir string) {
	w.Header().Set("Content-Type", "application/json")
	var h healthReport
	if !filepath.IsAbs(dir) || readReport(filepath.Join(dir, "health.json"), 4096, &h) != nil ||
		h.At.IsZero() || h.At.After(time.Now().Add(time.Minute)) || h.Web == nil || h.API == nil || h.BusinessDB == nil || h.AdminDB == nil ||
		h.Router == nil || h.Enabled == nil || h.Available == nil || (h.Model != "" && !allowedModel.MatchString(h.Model)) ||
		h.Free == nil || *h.Free < 0 || h.Total <= 0 || *h.Free > h.Total {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(h)
}

var managementID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var managementVersion = regexp.MustCompile("^[0-9a-f]{32}$")
var moduleName = regexp.MustCompile("^[a-z][a-z0-9_.-]{0,79}$")

type managementInput struct {
	Days    int               `json:"days,omitempty"`
	Payload map[string]string `json:"payload,omitempty"`
	Action  string            `json:"action"`
	Target  string            `json:"target,omitempty"`
	Module  string            `json:"module,omitempty"`
	Reason  string            `json:"reason,omitempty"`
	Version string            `json:"version,omitempty"`
	Search  string            `json:"search,omitempty"`
	Page    int               `json:"page,omitempty"`
}
type managementCommand struct {
	managementInput
	Actor string `json:"actor"`
	ID    string `json:"request_id"`
}
type managementItem struct {
	PendingOrders int    `json:"pending_orders,omitempty"`
	VIPRevision   string `json:"vip_revision,omitempty"`
	VIP           string `json:"vip,omitempty"`
	VIPUntil      string `json:"vip_until,omitempty"`
	Updated       string `json:"updated,omitempty"`
	Expires       string `json:"expires,omitempty"`
	ID            string `json:"id"`
	Label         string `json:"label"`
	Blocked       *bool  `json:"blocked"`
	Sessions      int    `json:"sessions"`
	Module        string `json:"module"`
	Active        bool   `json:"active"`
	Version       string `json:"version"`
}
type usageRow struct {
	Category   string `json:"category"`
	Feature    string `json:"feature"`
	Events     int64  `json:"events"`
	Businesses int64  `json:"businesses"`
}
type modelUsage struct {
	Model      string `json:"model"`
	Service    string `json:"service"`
	Requests   int64  `json:"requests"`
	Businesses int64  `json:"businesses"`
	Reported   int64  `json:"reported"`
	Tokens     string `json:"tokens"`
}

var usageModel = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,159}$")

type dailyUsage struct {
	AIRequests int64  `json:"ai_requests"`
	Day        string `json:"day"`
	Events     int64  `json:"events"`
	Businesses int64  `json:"businesses"`
	Receipts   int64  `json:"receipts"`
	Income     string `json:"income"`
}

var incomeDigits = regexp.MustCompile("^[0-9]{1,32}$")

type subscriptionSummary struct {
	Active   int64 `json:"active"`
	Expiring int64 `json:"expiring"`
	Sales    []struct {
		Module    string `json:"module"`
		Purchases int64  `json:"purchases"`
		Income    string `json:"income"`
	} `json:"sales"`
}
type managementReply struct {
	Subscriptions *subscriptionSummary `json:"subscriptions,omitempty"`
	Models        []modelUsage         `json:"models,omitempty"`
	AsOf          string               `json:"as_of,omitempty"`
	Daily         []dailyUsage         `json:"daily,omitempty"`
	Businesses    *int64               `json:"businesses,omitempty"`
	Usage         []usageRow           `json:"usage,omitempty"`
	Records       []map[string]any     `json:"records,omitempty"`
	Items         []managementItem     `json:"items"`
	More          bool                 `json:"more"`
	OK            *bool                `json:"ok,omitempty"`
	Error         bool                 `json:"error,omitempty"`
}

func validCutoff(value string) bool {
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}

func (in managementInput) valid() bool {
	if strings.IndexFunc(in.Reason+in.Search, unicode.IsControl) >= 0 {
		return false
	}
	if in.Action == "analytics" {
		return (in.Days == 1 || in.Days == 7 || in.Days == 30 || in.Days == 90) && in.Payload == nil &&
			in.Page == 0 && in.Target == "" && in.Search == "" && in.Reason == "" && in.Module == "" && in.Version == ""
	}
	if in.Days != 0 {
		return false
	}
	if in.Payload != nil {
		if len(in.Payload) == 0 || in.Page != 0 || in.Search != "" || in.Version != "" || in.Module != "" {
			return false
		}
		for k, v := range in.Payload {
			if strings.IndexFunc(v, unicode.IsControl) >= 0 || len(v) > 512 || !strings.Contains(" kind code label module tier price duration unit trial_days items percent starts ends quota destination key_ref webhook callback workspace id promo channel reference amount page days as_of updated revision description edition release decision ", " "+k+" ") || strings.Contains(k, " ") {
				return false
			}
		}
		n := utf8.RuneCountInString(strings.TrimSpace(in.Reason))
		switch in.Action {
		case "review_order":
			decision := in.Payload["decision"]
			return n >= 3 && n <= 256 && managementID.MatchString(in.Target) && len(in.Payload) == 3 && managementID.MatchString(in.Payload["id"]) && managementVersion.MatchString(in.Payload["revision"]) && (decision == "approve" || decision == "reject")
		case "store":
			if in.Payload["kind"] == "orders" {
				page, err := strconv.Atoi(in.Payload["page"])
				return n == 0 && managementID.MatchString(in.Target) && len(in.Payload) == 2 && err == nil && page >= 1 && page <= 1000000
			}
			if in.Payload["kind"] == "income" || in.Payload["kind"] == "subscriptions" {
				days := in.Payload["days"]
				page, err := strconv.Atoi(in.Payload["page"])
				return err == nil && page >= 1 && page <= 1000000 && len(in.Payload) == 4 && validCutoff(in.Payload["as_of"]) && in.Target == "" && n == 0 && (days == "1" || days == "7" || days == "30" || days == "90")
			}
			if _, ok := in.Payload["days"]; ok {
				return false
			}
			return n == 0 && (in.Target == "" || managementID.MatchString(in.Target))
		case "quote":
			return n == 0 && managementID.MatchString(in.Target)
		case "set_vip", "pay":
			return n >= 3 && n <= 256 && managementID.MatchString(in.Target)
		case "create_offer", "toggle_offer", "register_module":
			return n >= 3 && n <= 256 && in.Target == ""
		}
		return false
	}
	switch in.Action {
	case "list_users", "list_apps":
		return in.Page >= 1 && in.Page <= 1000000 && utf8.RuneCountInString(in.Search) <= 128 && in.Target == "" && in.Module == "" && in.Reason == "" && in.Version == ""
	case "pause_module", "resume_module":
		if !moduleName.MatchString(in.Module) {
			return false
		}
	case "suspend_user", "resume_user", "revoke_sessions":
		if in.Module != "" {
			return false
		}
	default:
		return false
	}
	n := utf8.RuneCountInString(strings.TrimSpace(in.Reason))
	return in.Page == 0 && in.Search == "" && n >= 3 && n <= 256 && managementID.MatchString(in.Target) && managementVersion.MatchString(in.Version)
}

func (out managementReply) valid(action string) bool {
	if out.Error {
		return false
	}
	if report := out.Subscriptions; report != nil {
		if action != "store" || out.Records == nil || len(out.Records) > 10 || out.OK != nil || out.Items != nil || out.Usage != nil || out.Models != nil || out.Daily != nil || out.Businesses != nil || out.AsOf != "" ||
			report.Expiring < 0 || report.Active < report.Expiring || report.Sales == nil || len(report.Sales) > 10 {
			return false
		}
		for _, sale := range report.Sales {
			if !moduleName.MatchString(sale.Module) || sale.Purchases < 1 || !incomeDigits.MatchString(sale.Income) {
				return false
			}
		}
		for _, r := range out.Records {
			customer, _ := r["customer"].(string)
			label, _ := r["label"].(string)
			module, _ := r["module"].(string)
			until, _ := r["valid_until"].(string)
			if len(r) != 4 || customer == "" || label == "" || !moduleName.MatchString(module) || !validCutoff(until) {
				return false
			}
		}
		return true
	}
	if action == "analytics" {
		if out.Models == nil || len(out.Models) > 10 || !validCutoff(out.AsOf) || out.Businesses == nil || *out.Businesses < 0 || len(out.Daily) < 1 || len(out.Daily) > 90 {
			return false
		}
		for _, m := range out.Models {
			switch m.Service {
			case "managed", "openai", "deepseek", "unknown":
			default:
				return false
			}
			if !usageModel.MatchString(m.Model) || strings.HasPrefix(strings.ToLower(m.Model), "sk-") ||
				!incomeDigits.MatchString(m.Tokens) || m.Businesses < 1 || m.Businesses > *out.Businesses ||
				m.Requests < m.Businesses || m.Reported < 0 || m.Reported > m.Requests || (m.Reported == 0 && m.Tokens != "0") {
				return false
			}
		}
		for _, d := range out.Daily {
			if _, err := time.Parse("2006-01-02", d.Day); err != nil || d.AIRequests < 0 || d.AIRequests > d.Events || d.Events < d.Businesses || d.Businesses < 0 || d.Businesses > *out.Businesses || d.Receipts < 0 || !incomeDigits.MatchString(d.Income) {
				return false
			}
		}
		if out.Usage == nil || len(out.Usage) > 128 || out.Items != nil || out.Records != nil || out.OK != nil || out.More {
			return false
		}
		for _, item := range out.Usage {
			if !moduleName.MatchString(item.Category) || (item.Feature != "" && !moduleName.MatchString(item.Feature)) ||
				item.Businesses < 1 || item.Events < item.Businesses {
				return false
			}
		}
		return true
	}
	if out.Models != nil || out.AsOf != "" || out.Usage != nil || out.Daily != nil || out.Businesses != nil {
		return false
	}
	if action == "store" || action == "quote" {
		if out.OK != nil {
			return !*out.OK && out.Records == nil
		}
		if out.Records == nil || len(out.Records) > 10 {
			return false
		}
		for _, rec := range out.Records {
			for key, v := range rec {
				if !strings.Contains(" id workspace kind code label module tier price duration unit trial_days items percent starts ends quota destination key_ref webhook callback enabled updated used lines reference amount paid_at valid_from valid_until promo revision release previous credit carried applied remaining quote_until ", " "+key+" ") || strings.Contains(key, " ") {
					return false
				}
				switch v.(type) {
				case nil, string, bool, float64:
				default:
					return false
				}
			}
		}
		return true
	}
	if out.Records != nil {
		return false
	}
	if !strings.HasPrefix(action, "list_") {
		return out.OK != nil && out.Items == nil
	}
	if out.Items == nil || len(out.Items) > 10 || out.OK != nil {
		return false
	}
	for _, item := range out.Items {
		if !managementID.MatchString(item.ID) || !managementVersion.MatchString(item.Version) || item.Blocked == nil || item.Sessions < 0 || item.PendingOrders < 0 ||
			len(item.Label) > 1024 || (action == "list_apps" && !moduleName.MatchString(item.Module)) || (action == "list_users" && item.Module != "") {
			return false
		}
	}
	return true
}

func dispatchManagement(ctx context.Context, dir string, cmd managementCommand) (managementReply, error) {
	var out managementReply
	if !filepath.IsAbs(dir) {
		return out, os.ErrInvalid
	}
	data, err := json.Marshal(cmd)
	if err != nil || len(data) > 4096 {
		return out, os.ErrInvalid
	}
	file, err := os.CreateTemp(filepath.Join(dir, "in"), ".pending-*")
	if err != nil {
		return out, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err == nil {
		err = file.Chmod(0640)
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil || ctx.Err() != nil {
		return out, os.ErrInvalid
	}
	path := filepath.Join(dir, "in", cmd.ID+".json")
	if err = os.Rename(file.Name(), path); err != nil {
		return out, err
	}
	defer os.Remove(path)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-tick.C:
			err = readReport(filepath.Join(dir, "out", cmd.ID+".json"), 32768, &out)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil || (out.Subscriptions != nil) != (cmd.Action == "store" && cmd.Payload["kind"] == "subscriptions") || !out.valid(cmd.Action) || (cmd.Action == "analytics" && len(out.Daily) != cmd.Days) {
				return out, os.ErrInvalid
			}
			return out, nil
		}
	}
}

func serveManagement(w http.ResponseWriter, r *http.Request, dir, actor, role string) {
	var input managementInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if r.Method != "POST" || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" ||
		dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !input.valid() {
		http.Error(w, "Invalid request", 400)
		return
	}
	if role == "BILLING_STAFF" {
		switch input.Action {
		case "list_users", "store", "quote", "pay", "set_vip", "review_order":
		default:
			denied(w)
			return
		}
	}
	if role == "BILLING_STAFF" && input.Action == "store" && (input.Payload["kind"] == "catalog" || input.Payload["kind"] == "income" || input.Payload["kind"] == "subscriptions") {
		denied(w)
		return
	}
	var id [16]byte
	rand.Read(id[:])
	id[6] = (id[6] & 15) | 64
	id[8] = (id[8] & 63) | 128
	cmd := managementCommand{input, actor, fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])}
	out, err := dispatchManagement(r.Context(), dir, cmd)
	if err != nil {
		unavailable(w)
		return
	}
	if role == "BILLING_STAFF" {
		for _, r := range out.Records {
			delete(r, "key_ref")
			delete(r, "callback")
			delete(r, "webhook")
		}
	}
	json.NewEncoder(w).Encode(out)
}
