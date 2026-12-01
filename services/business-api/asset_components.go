package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

const maxComponents = 100

var componentCode = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type assetComponent struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Cost int64  `json:"asset_cost_idr"`
}

type componentRoster struct {
	WorkspaceID string           `json:"workspace_id"`
	AssetID     string           `json:"asset_id"`
	Revision    int64            `json:"revision"`
	Items       []assetComponent `json:"items"`
}

// The owner and staff can read history after revocation. Writes share the
// workspace lock with handover so it sees exactly one roster revision.
func (s *server) componentTx(w http.ResponseWriter, r *http.Request, targetParam string) (tx *sql.Tx, wsID, targetID, subject string) {
	if !s.requireDB(w) {
		return
	}
	subject, ok := s.authedSubject(w, r)
	if !ok {
		return
	}
	wsID = strings.ToLower(r.PathValue("id"))
	targetID = strings.ToLower(r.PathValue(targetParam))
	if !isValidUUID(wsID) || !isValidUUID(targetID) || r.URL.RawQuery != "" || r.URL.ForceQuery ||
		(r.Method == http.MethodGet && r.ContentLength != 0) {
		writeError(w, http.StatusBadRequest, "parameter komponen tidak valid")
		return
	}
	write := r.Method == http.MethodPost
	var err error
	if write {
		tx, err = beginTenant(s.db, subject, wsID)
	} else {
		tx, err = beginTenantSnapshot(r.Context(), s.db, subject, wsID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "transaksi gagal")
		return
	}
	allowed := true
	if write {
		_, err = tx.ExecContext(r.Context(), `SELECT app.lock_component_workspace($1)`, wsID)
	} else {
		err = tx.QueryRowContext(r.Context(), `SELECT app.has_permission($1,$2,'view_workspace')`, wsID, subject).Scan(&allowed)
	}
	if err != nil || !allowed {
		tx.Rollback()
		tx = nil
		var pgErr *pgconn.PgError
		if err == nil || (errors.As(err, &pgErr) && pgErr.Code == "42501") {
			writeError(w, http.StatusForbidden, "akses komponen ditolak")
		} else {
			writeError(w, http.StatusInternalServerError, "akses komponen gagal diperiksa")
		}
	}
	return
}

func readRosterChange(w http.ResponseWriter, r *http.Request) ([]assetComponent, int64, bool) {
	var body struct {
		Revision *int64 `json:"expected_revision"`
		Items    []struct {
			Code string `json:"code"`
			Name string `json:"name"`
			Cost *int64 `json:"asset_cost_idr"`
		} `json:"items"`
	}
	if err := decodeStrictJSON(w, r, &body); err != nil || body.Revision == nil || *body.Revision < 0 ||
		body.Items == nil || len(body.Items) > maxComponents {
		return nil, 0, false
	}
	items := make([]assetComponent, 0, len(body.Items))
	seen := make(map[string]bool, len(body.Items))
	for _, item := range body.Items {
		name := strings.TrimSpace(item.Name)
		if !componentCode.MatchString(item.Code) || seen[item.Code] || name == "" ||
			utf8.RuneCountInString(name) > 120 || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
			item.Cost == nil || *item.Cost < 0 || *item.Cost > 9007199254740991 {
			return nil, 0, false
		}
		seen[item.Code] = true
		items = append(items, assetComponent{item.Code, name, *item.Cost})
	}
	slices.SortFunc(items, func(a, b assetComponent) int { return strings.Compare(a.Code, b.Code) })
	return items, *body.Revision, true
}

func (s *server) handleAssetComponents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var items []assetComponent
	var expected int64
	if r.Method == http.MethodPost {
		var ok bool
		items, expected, ok = readRosterChange(w, r)
		if !ok {
			writeError(w, http.StatusBadRequest, "daftar komponen tidak valid")
			return
		}
	}
	tx, ws, asset, _ := s.componentTx(w, r, "asset_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, http.StatusInternalServerError, "daftar komponen gagal diproses") }
	if items != nil {
		var active bool
		if err := tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM module_installations i
			JOIN module_entitlements e USING(workspace_id,module_id,version)
			WHERE i.workspace_id=$1 AND i.module_id='rental.basic' AND i.status='active')`, ws).Scan(&active); err != nil {
			fail()
			return
		}
		if !active {
			writeError(w, http.StatusForbidden, "Rental belum aktif atau belum menjadi hak usaha")
			return
		}
	}
	var raw []byte
	current := componentRoster{WorkspaceID: ws, AssetID: asset}
	err := tx.QueryRowContext(r.Context(), `SELECT COALESCE(p.revision,0), COALESCE(p.items,'[]'::jsonb)
		FROM physical_assets a LEFT JOIN LATERAL (SELECT revision,items FROM asset_component_rosters
			WHERE workspace_id=a.workspace_id AND asset_id=a.id ORDER BY revision DESC LIMIT 1) p ON true
		WHERE a.workspace_id=$1 AND a.id=$2`, ws, asset).Scan(&current.Revision, &raw)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "aset tidak ditemukan")
		return
	}
	if err != nil || json.Unmarshal(raw, &current.Items) != nil {
		fail()
		return
	}
	if items != nil {
		same := slices.Equal(current.Items, items)
		if expected != current.Revision && !(same && expected == current.Revision-1) {
			writeError(w, http.StatusConflict, "daftar komponen sudah berubah, muat ulang sebelum menyimpan")
			return
		}
		if !same {
			current.Revision++
			current.Items = items
			raw, err = json.Marshal(items)
			if err != nil {
				fail()
				return
			}
			_, err = tx.ExecContext(r.Context(), `INSERT INTO asset_component_rosters(workspace_id,asset_id,revision,items)
				VALUES ($1,$2,$3,$4::jsonb)`, ws, asset, current.Revision, string(raw))
			if err != nil {
				fail()
				return
			}
		}
	}
	if err = tx.Commit(); err != nil {
		fail()
		return
	}
	writeJSON(w, http.StatusOK, current)
}
