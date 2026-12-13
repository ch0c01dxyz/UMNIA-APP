package main

import (
	"database/sql"
	"errors"
	"time"
)

var billingRules = map[string]struct{ unit, version string }{
	"day":   {"24h", "elapsed_24h_ceil_v1"},
	"week":  {"7d", "elapsed_7d_ceil_v1"},
	"month": {"calendar_month", "calendar_month_jakarta_ceil_v1"},
}

func optionalPriceEnd(t *time.Time) *string {
	if t == nil {
		return nil
	}
	end := formatRentalTimeUTC(*t)
	return &end
}

func effectivePrice(tx *sql.Tx, workspaceID, itemID string, start time.Time) (priceRow, error) {
	return scanPriceRow(tx.QueryRow(`SELECT `+priceColumns+`
        FROM price_versions
        WHERE workspace_id=$1 AND catalog_item_id=$2 AND price_list_id='standard'
          AND valid_from <= $3 AND (valid_to IS NULL OR $3 < valid_to)
          AND (retired_at IS NULL OR $3 < retired_at)
        ORDER BY (valid_to IS NOT NULL) DESC, valid_from DESC LIMIT 1`, workspaceID, itemID, start))
}

var errStartPriceAvailable = errors.New("tarif pada waktu mulai sewa tersedia")

// A current quote is an explicit fallback. Accept reuses this selection under the workspace lock.
func selectQuotePrice(tx *sql.Tx, ws, item string, start, now time.Time, useCurrent bool) (priceRow, error) {
	price, err := effectivePrice(tx, ws, item, start)
	if !useCurrent {
		return price, err
	}
	if err == nil {
		return priceRow{}, errStartPriceAvailable
	}
	if err != sql.ErrNoRows {
		return priceRow{}, err
	}
	return effectivePrice(tx, ws, item, now)
}

func billableUnits(starts, ends time.Time, period string) (int64, bool) {
	days, ok := ceilUnits24h(starts, ends)
	if !ok {
		return 0, false
	}
	switch period {
	case "day":
		return days, true
	case "week":
		return (days + 6) / 7, true
	case "month":
		loc, err := time.LoadLocation("Asia/Jakarta")
		if err != nil {
			return 0, false
		}
		start, end := starts.In(loc), ends.In(loc)
		months := 12*(end.Year()-start.Year()) + int(end.Month()-start.Month())
		// Clamp from the original start date, so Jan 31 goes to Feb 28/29 and then Mar 31.
		lastDay := time.Date(end.Year(), end.Month()+1, 0, 12, 0, 0, 0, loc).Day()
		anniversary := time.Date(end.Year(), end.Month(), min(start.Day(), lastDay), start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), loc)
		if end.After(anniversary) {
			months++
		}
		return int64(max(1, months)), true
	default:
		return 0, false
	}
}
