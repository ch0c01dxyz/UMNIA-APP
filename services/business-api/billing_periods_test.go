package main

import (
	"strconv"
	"testing"
	"time"
)

func TestBillableCalendarBoundaries(t *testing.T) {
	for _, tc := range []struct {
		period, start, end string
		want               int64
	}{
		{"week", "2047-01-01T12:00:00Z", "2047-01-08T12:00:00Z", 1},
		{"week", "2047-01-01T12:00:00Z", "2047-01-08T12:00:00.000001Z", 2},
		// 17:30 UTC is 00:30 the next day in Jakarta.
		{"month", "2047-01-30T17:30:00Z", "2047-02-27T17:30:00Z", 1},
		{"month", "2048-01-30T17:30:00Z", "2048-02-28T17:30:00Z", 1},
		{"month", "2048-01-30T17:30:00Z", "2048-02-28T17:30:00.000001Z", 2},
		{"month", "2048-01-30T17:30:00Z", "2048-03-30T17:30:00Z", 2},
		{"month", "2047-12-15T10:00:00Z", "2048-01-15T10:00:00Z", 1},
	} {
		t.Run(tc.period+"_"+tc.end, func(t *testing.T) {
			start, err := time.Parse(time.RFC3339Nano, tc.start)
			if err != nil {
				t.Fatal(err)
			}
			end, err := time.Parse(time.RFC3339Nano, tc.end)
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := billableUnits(start, end, tc.period); !ok || got != tc.want {
				t.Fatalf("billableUnits = %d, %v; want %d, true", got, ok, tc.want)
			}
		})
	}
}

func TestPriceDefaultsAndScheduledOverride(t *testing.T) {
	env := setupAgreedPrice(t)
	cust, item := seedDraftRefs(t, env, "SKU-CALENDAR")
	activateRental(t, env)
	create := func(key string, body map[string]any, status int) map[string]any {
		t.Helper()
		code, p := createPrice(t, env.srv, env.wsA, item, env.ownerToken, key, body)
		if code != status {
			t.Fatalf("create %s: %d %v, want %d", key, code, p, status)
		}
		return p
	}
	body := map[string]any{"amount_minor": "350000", "currency": "IDR", "billing_period": "month"}
	create("invalid-null", map[string]any{"amount_minor": "350000", "currency": "IDR", "billing_period": nil}, 400)
	original := create("default", body, 201)
	if original["valid_to"] != nil || original["recorded_at"] != original["valid_from"] {
		t.Fatal(original)
	}
	if replay := create("default", body, 200); replay["id"] != original["id"] {
		t.Fatal(replay)
	}
	year := dbCutoff(t, env.boot).Year() + 1
	start := time.Date(year, 1, 31, 9, 0, 0, 0, time.UTC)
	end := time.Date(year, 3, 31, 9, 0, 0, 0, time.UTC)
	draft := insertDraftFixture(t, env.boot, env.wsA, cust, item, "draft", start.Format(time.RFC3339), end.Format(time.RFC3339))
	quote := func(version any, period, total string) {
		t.Helper()
		code, q := getQuote(t, env.srv, env.wsA, draft, env.ownerToken)
		if code != 200 || q["price_version_id"] != version || q["billing_period"] != period || q["total_minor"] != total {
			t.Fatalf("quote: %d %v", code, q)
		}
	}
	quote(original["id"], "month", "700000")
	code, fact := acceptPrice(t, env.srv, env.wsA, draft, env.ownerToken, "agree", acceptBody(original["id"].(string), "700000"))
	if code != 201 || fact["billing_period"] != "month" {
		t.Fatalf("accept: %d %v", code, fact)
	}
	body["billing_period"] = "week"
	create("default", body, 409)
	replacement := create("replacement", body, 201)
	quote(replacement["id"], "week", "3150000")
	schedule := create("scheduled", priceBody(start, start.Add(time.Hour), "1", "IDR"), 201)
	days, _ := billableUnits(start, end, "day")
	quote(schedule["id"], "day", strconv.FormatInt(days, 10))
	code, fact = getAgreedPrice(t, env.srv, env.wsA, draft, env.ownerToken)
	if code != 200 || fact["billing_period"] != "month" || fact["total_minor"] != "700000" {
		t.Fatalf("stored agreement: %d %v", code, fact)
	}
}
func TestCurrentPriceRequiresExplicitFallback(t *testing.T) {
	env := setupAgreedPrice(t)
	cust, item := seedDraftRefs(t, env, "SKU-CURRENT")
	activateRental(t, env)
	start := dbCutoff(t, env.boot).Add(-48 * time.Hour)
	draft := insertDraftFixture(t, env.boot, env.wsA, cust, item, "old", start.Format(time.RFC3339), start.Add(24*time.Hour).Format(time.RFC3339))
	quote := func(id, query string, want int) map[string]any {
		t.Helper()
		code, body := doJSON(t, env.srv, "GET", "/workspaces/"+env.wsA+"/rental/contracts/"+id+"/quote"+query, env.ownerToken, nil)
		if code != want {
			t.Fatalf("quote %q: %d %v, want %d", query, code, body, want)
		}
		return body
	}
	create := func(key, amount string) string {
		t.Helper()
		code, p := createPrice(t, env.srv, env.wsA, item, env.ownerToken, key, map[string]any{"amount_minor": amount, "currency": "IDR"})
		if code != 201 {
			t.Fatalf("create: %d %v", code, p)
		}
		return p["id"].(string)
	}
	accept := func(post map[string]any, status int) map[string]any {
		t.Helper()
		code, result := acceptPrice(t, env.srv, env.wsA, draft, env.ownerToken, "accept-current", post)
		if code != status {
			t.Fatalf("accept %d %v, want %d", code, result, status)
		}
		return result
	}
	const current = "?price_basis=current"
	quote(draft, current, 404)
	original := create("p1", "10000")
	quote(draft, "", 404)
	quote(draft, "?price_basis=unknown", 400)
	q := quote(draft, current, 200)
	if q["price_basis"] != "current" || q["priced_at"] == nil || q["total_minor"] != "10000" || q["price_version_id"] != original {
		t.Fatal(q)
	}
	// When the rental start is covered, even an explicit request cannot replace the historical rate.
	future := start.Add(72 * time.Hour)
	covered := insertDraftFixture(t, env.boot, env.wsA, cust, item, "covered", future.Format(time.RFC3339), future.Add(time.Hour).Format(time.RFC3339))
	quote(covered, current, 409)
	post := acceptBody(original, "10000")
	accept(post, 404)
	post["price_basis"] = nil
	accept(post, 400)
	post["price_basis"] = "current"
	replacement := create("p2", "11000")
	accept(post, 409)
	post["expected_price_version_id"], post["expected_total_minor"] = replacement, "11000"
	saved := accept(post, 201)
	if saved["priced_at"] != saved["accepted_at"] || saved["price_basis"] != "current" {
		t.Fatal(saved)
	}
	create("p3", "12000")
	if replay := accept(post, 200); replay["id"] != saved["id"] || replay["priced_at"] != saved["priced_at"] {
		t.Fatal(replay)
	}
	delete(post, "price_basis")
	accept(post, 409)
	code, fact := getAgreedPrice(t, env.srv, env.wsA, draft, env.ownerToken)
	if code != 200 || fact["price_basis"] != "current" || fact["total_minor"] != "11000" {
		t.Fatal(fact)
	}
}
